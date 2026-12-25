package pack

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Hooks connect the copy engine to whoever is watching it.
type Hooks struct {
	// Gate blocks while the transfer is paused.
	Gate func(ctx context.Context) error
	// Moved reports raw bytes processed and bytes that actually went over the wire.
	Moved func(raw, stored int64)
	// Files reports files touched by a block and how many of them were finished.
	Files func(names []string, finished int)
	// NextDrive is asked for a drive root when a new part has to be started.
	NextDrive func(ctx context.Context, part int, left int64) (string, error)
	// NextPart is asked for the package folder that holds the part starting at pos.
	NextPart func(ctx context.Context, part int, pos int64) (string, Part, error)
	// PartDone fires after a part is safely on the drive (export) or fully read (import).
	PartDone func(p Part, drive string)
}

type ExportOptions struct {
	Compress   bool
	Cover      string // upright artwork to include, "" for none
	Hero       string // the same for wide artwork
	Free       func(drive string) int64
	Reserve    int64 // bytes to leave free on every drive
	VolumeSize int64 // largest data file
	MinPart    int64 // don't start a part when less than this fits
}

func (o *ExportOptions) defaults() {
	if o.Reserve == 0 {
		o.Reserve = 24 << 20
	}
	if o.VolumeSize == 0 {
		o.VolumeSize = 4_000_000_000
	}
	if o.MinPart == 0 {
		o.MinPart = 32 << 20
	}
}

type block struct {
	buf    []byte // headerSize bytes of room, then raw data
	out    []byte // header+payload ready to write (aliases buf or zbuf)
	zbuf   []byte
	hdr    blockHeader
	segs   []segment
	err    error
	ready  chan struct{}
	sealed bool
}

func workers() int { return max(2, min(runtime.NumCPU(), 6)) }

// smallFiles limits how many small files are opened at the same time inside one block.
const smallFiles = 8

type pool struct{ p sync.Pool }

func newPool() *pool {
	return &pool{p: sync.Pool{New: func() any { return &block{buf: make([]byte, headerSize+BlockSize)} }}}
}
func (p *pool) get() *block {
	b := p.p.Get().(*block)
	b.err, b.segs, b.sealed, b.out, b.ready = nil, nil, false, nil, make(chan struct{})
	return b
}
func (p *pool) put(b *block) { p.p.Put(b) }

// ErrNoRoom is returned by NextDrive implementations that have nothing left to offer.
var ErrNoRoom = errors.New("no_room")

// Export writes the package. It returns the package folders it created, also on error.
func Export(ctx context.Context, ix *Index, root string, opt ExportOptions, h Hooks) (dirs []string, err error) {
	opt.defaults()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	n := workers()
	pl := newPool()
	order := make(chan *block, n*2)
	work := make(chan *block, n*2)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	// Stage 1: read files in stream order.
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(order)
		defer close(work)
		r := &srcReader{ix: ix, root: root}
		defer r.close()
		cur := cursor{files: ix.Files}
		for pos := int64(0); pos < ix.Size; {
			b := pl.get()
			ln := int(min(int64(BlockSize), ix.Size-pos))
			b.hdr = blockHeader{Offset: pos, Raw: uint32(ln)}
			b.segs = cur.next(ln)
			b.err = r.fill(b.buf[headerSize:headerSize+ln], b.segs)
			pos += int64(ln)
			select {
			case order <- b:
			case <-ctx.Done():
				return
			}
			if b.err != nil {
				close(b.ready)
				return
			}
			select {
			case work <- b:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Stage 2: checksum and compress in parallel.
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var enc *zstd.Encoder
			if opt.Compress {
				enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithEncoderConcurrency(1),
					zstd.WithEncoderCRC(false), zstd.WithWindowSize(BlockSize))
				defer enc.Close()
			}
			for b := range work {
				seal(b, enc)
				close(b.ready)
			}
		}()
	}

	// Stage 3: write in order, moving to the next drive when one is full.
	w := &partWriter{ix: ix, opt: opt, h: h}
	defer func() {
		dirs = w.dirs
		if err != nil {
			w.abort()
		}
	}()
	pos := int64(0)
	for {
		var b *block
		var ok bool
		select {
		case b, ok = <-order:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if !ok {
			break
		}
		select {
		case <-b.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if b.err != nil {
			return nil, b.err
		}
		if h.Gate != nil {
			if err := h.Gate(ctx); err != nil {
				return nil, err
			}
		}
		if err := w.write(ctx, b); err != nil {
			return nil, err
		}
		pos += int64(b.hdr.Raw)
		report(h, ix, b)
		pl.put(b)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if pos != ix.Size {
		return nil, io.ErrUnexpectedEOF
	}
	if ix.Size == 0 { // a game made only of empty files still needs one part
		if err := w.open(ctx, 0); err != nil {
			return nil, err
		}
	}
	return nil, w.finish(true)
}

func report(h Hooks, ix *Index, b *block) {
	if h.Moved != nil {
		h.Moved(int64(b.hdr.Raw), int64(b.hdr.Stored)+headerSize)
	}
	if h.Files != nil {
		done := 0
		names := make([]string, 0, 4)
		step := max(1, len(b.segs)/4)
		for i, s := range b.segs {
			if s.off+int64(s.n) == ix.Files[s.file].Size {
				done++
			}
			if i%step == 0 || i == len(b.segs)-1 {
				names = append(names, ix.Files[s.file].Path)
			}
		}
		h.Files(names, done)
	}
}

func seal(b *block, enc *zstd.Encoder) {
	raw := b.buf[headerSize : headerSize+int(b.hdr.Raw)]
	b.hdr.Sum = crc32.Checksum(raw, castagnoli)
	b.hdr.Stored = b.hdr.Raw
	b.out = b.buf[:headerSize+len(raw)]
	if enc != nil {
		if cap(b.zbuf) < headerSize+maxStored {
			b.zbuf = make([]byte, headerSize, headerSize+maxStored)
		}
		z := enc.EncodeAll(raw, b.zbuf[:headerSize])
		if len(z)-headerSize < len(raw)*96/100 { // keep it only when it pays off
			b.zbuf = z
			b.hdr.Flags |= flagZstd
			b.hdr.Stored = uint32(len(z) - headerSize)
			b.out = z
		}
	}
	b.hdr.put(b.out)
}

// srcReader reads the game's files. Big files are read sequentially through one open handle;
// files that fit entirely in a block are opened in parallel.
type srcReader struct {
	ix   *Index
	root string
	f    *os.File
	open int
}

func (r *srcReader) close() {
	if r.f != nil {
		r.f.Close()
		r.f = nil
	}
}

func (r *srcReader) path(i int) string {
	f := r.ix.Files[i]
	return filepath.Join(r.root, filepath.FromSlash(f.Path))
}

func (r *srcReader) fill(dst []byte, segs []segment) error {
	var wg sync.WaitGroup
	sem := make(chan struct{}, smallFiles)
	errs := make(chan error, len(segs))
	for _, s := range segs {
		want := r.ix.Files[s.file].Size
		if s.off == 0 && int64(s.n) == want {
			if want == 0 {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(s segment) {
				defer func() { <-sem; wg.Done() }()
				f, err := openSized(r.path(s.file), want)
				if err == nil {
					_, err = io.ReadFull(f, dst[s.at:s.at+s.n])
					f.Close()
				}
				if err != nil {
					errs <- srcErr(err)
				}
			}(s)
			continue
		}
		if r.f == nil || r.open != s.file {
			r.close()
			f, err := openSized(r.path(s.file), want)
			if err != nil {
				wg.Wait()
				return srcErr(err)
			}
			r.f, r.open = f, s.file
		}
		if _, err := r.f.ReadAt(dst[s.at:s.at+s.n], s.off); err != nil && !(err == io.EOF && s.off+int64(s.n) == want) {
			wg.Wait()
			return srcErr(err)
		}
		if s.off+int64(s.n) == want {
			r.close()
		}
	}
	wg.Wait()
	select {
	case err := <-errs:
		return err
	default:
		return nil
	}
}

func srcErr(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrNotExist) {
		return ErrChanged
	}
	return err
}

func openSized(path string, want int64) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && st.Size() != want {
		err = ErrChanged
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// syncEvery keeps the operating system from hoarding gigabytes of unwritten data, so the
// progress bar shows what is really on the drive.
const syncEvery = 128 << 20

type partWriter struct {
	ix    *Index
	opt   ExportOptions
	h     Hooks
	dirs  []string
	n     int // current part number
	drive string
	dir   string
	part  Part
	room  int64
	f     *os.File
	vol   int
	size  int64 // bytes in the current volume
	dirty int64
	busy  bool
}

func (w *partWriter) open(ctx context.Context, pos int64) error {
	for {
		drive, err := w.h.NextDrive(ctx, w.n+1, w.ix.Size-pos)
		if err != nil {
			return err
		}
		dir := SetDir(drive, w.ix.Info)
		if err := w.prepare(dir); err != nil {
			if isFull(err) {
				Remove(dir)
				continue
			}
			return err
		}
		room := w.opt.Free(drive) - w.opt.Reserve
		if room < min(w.opt.MinPart, w.ix.Size-pos+headerSize) {
			if _, had := w.has(dir); !had {
				Remove(dir)
			}
			continue
		}
		if _, had := w.has(dir); !had {
			w.dirs = append(w.dirs, dir)
		}
		w.n++
		w.drive, w.dir, w.room, w.vol, w.busy = drive, dir, room, 0, true
		w.part = Part{Set: w.ix.Set, Part: w.n, Start: pos, End: pos}
		return w.volume()
	}
}

func (w *partWriter) has(dir string) (int, bool) {
	for i, d := range w.dirs {
		if d == dir {
			return i, true
		}
	}
	return 0, false
}

func (w *partWriter) prepare(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "index.json"), w.ix); err != nil {
		return err
	}
	for name, art := range map[string]string{"cover.jpg": w.opt.Cover, "hero.jpg": w.opt.Hero} {
		if b, err := os.ReadFile(art); art != "" && err == nil && len(b) < 8<<20 {
			_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
		}
	}
	return writeJSON(filepath.Join(dir, "info.json"), w.ix.Info)
}

func volumeName(part, vol int) string { return fmt.Sprintf("part-%03d.%03d.eco", part, vol) }

func (w *partWriter) volume() error {
	f, err := os.Create(filepath.Join(w.dir, volumeName(w.n, w.vol)))
	if err != nil {
		return err
	}
	w.f, w.size, w.dirty = f, 0, 0
	w.vol++
	return nil
}

func (w *partWriter) closeVolume() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Sync()
	if e := w.f.Close(); err == nil {
		err = e
	}
	w.f = nil
	return err
}

func (w *partWriter) write(ctx context.Context, b *block) error {
	for {
		if !w.busy {
			if err := w.open(ctx, b.hdr.Offset); err != nil {
				return err
			}
		}
		need := int64(len(b.out))
		if need > w.room {
			if err := w.finish(false); err != nil {
				return err
			}
			continue
		}
		if w.size+need > w.opt.VolumeSize {
			if err := w.closeVolume(); err != nil {
				return err
			}
			if err := w.volume(); err != nil {
				return err
			}
		}
		_, err := w.f.Write(b.out)
		if err == nil && w.dirty+need >= syncEvery {
			err = w.f.Sync()
			w.dirty = -need
		}
		if err != nil {
			if !isFull(err) {
				return driveErr(err, w.dir)
			}
			// Less room than the system promised: drop the torn block and go on elsewhere.
			if err := w.f.Truncate(w.size); err != nil {
				return driveErr(err, w.dir)
			}
			w.room = 0
			continue
		}
		w.dirty += need
		w.size += need
		w.room -= need
		w.part.End += int64(b.hdr.Raw)
		w.part.Stored += need
		return nil
	}
}

func (w *partWriter) finish(last bool) error {
	if !w.busy {
		return nil
	}
	if err := w.closeVolume(); err != nil {
		return driveErr(err, w.dir)
	}
	w.busy = false
	w.part.Volumes, w.part.Last = w.vol, last
	if w.part.End == w.part.Start && w.ix.Size > 0 { // nothing fitted after all
		for v := 0; v < w.vol; v++ {
			os.Remove(filepath.Join(w.dir, volumeName(w.n, v)))
		}
		w.n--
		return nil
	}
	if err := writeJSON(filepath.Join(w.dir, fmt.Sprintf("part-%03d.json", w.n)), w.part); err != nil {
		return driveErr(err, w.dir)
	}
	if w.h.PartDone != nil {
		w.h.PartDone(w.part, w.drive)
	}
	return nil
}

func (w *partWriter) abort() {
	if w.f != nil {
		w.f.Close()
		w.f = nil
	}
}

func driveErr(err error, dir string) error {
	if _, e := os.Stat(dir); e != nil {
		return ErrDriveGone
	}
	return err
}
