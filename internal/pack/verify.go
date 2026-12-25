package pack

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Reason says what is wrong with a file.
type Reason string

const (
	Damaged Reason = "damaged" // the drive returned something else than what was written
	Changed Reason = "changed" // good on the drive, but different from the file on this computer
	Missing Reason = "missing" // good on the drive, not on this computer
)

// Verdict collects the outcome of checking a package.
type Verdict struct {
	mu  sync.Mutex
	ix  *Index
	bad map[int]Reason
}

func NewVerdict(ix *Index) *Verdict { return &Verdict{ix: ix, bad: map[int]Reason{}} }

func (v *Verdict) add(file int, r Reason) {
	v.mu.Lock()
	if v.bad[file] != Damaged {
		v.bad[file] = r
	}
	v.mu.Unlock()
}

func (v *Verdict) known(file int) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.bad[file] != ""
}

// Files lists the files with the given problem, in package order.
func (v *Verdict) Files(r Reason) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	var ids []int
	for i, x := range v.bad {
		if x == r {
			ids = append(ids, i)
		}
	}
	slices.Sort(ids)
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = v.ix.Files[id].Path
	}
	return out
}

// seek positions the cursor at a block that starts at pos.
func (c *cursor) seek(pos int64) {
	c.i, c.off = 0, 0
	if pos == 0 {
		return
	}
	for at := int64(0); c.i < len(c.files); c.i++ {
		if n := c.files[c.i].Size; at+n > pos {
			c.off = pos - at
			return
		} else {
			at += n
		}
	}
}

// VerifyPart reads one part back from the drive, past the system's file cache, and checks every
// block. With local set it also compares the contents byte by byte with the game's folder.
// Problems with files go to v; the error is for things that stop the check altogether.
func VerifyPart(ctx context.Context, ix *Index, local, dir string, p Part, h Hooks, v *Verdict) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n := workers()
	pl := newPool()
	order := make(chan *block, n*2)
	work := make(chan *block, n*2)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	var readErr error // written before order is closed
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(order)
		defer close(work)
		_, readErr = readPart(ctx, dir, p, p.Start, pl, order, work, openUncached)
	}()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dec, _ := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(4*BlockSize))
			defer dec.Close()
			for b := range work {
				b.err = open(b, dec)
				close(b.ready)
			}
		}()
	}

	c := &comparer{ix: ix, local: local, v: v}
	defer c.close()
	cur := cursor{files: ix.Files}
	cur.seek(p.Start)
	pos := p.Start
	if p.Start == p.End { // only empty files
		c.block(nil, cur.next(0))
	}
	for {
		var b *block
		var ok bool
		select {
		case b, ok = <-order:
		case <-ctx.Done():
			return ctx.Err()
		}
		if !ok {
			break
		}
		select {
		case <-b.ready:
		case <-ctx.Done():
			return ctx.Err()
		}
		if h.Gate != nil {
			if err := h.Gate(ctx); err != nil {
				return err
			}
		}
		b.segs = cur.next(int(b.hdr.Raw))
		if b.err != nil {
			for _, s := range b.segs {
				v.add(s.file, Damaged)
			}
		} else if local != "" {
			c.block(b.out, b.segs)
		}
		pos += int64(b.hdr.Raw)
		report(h, ix, b)
		pl.put(b)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if readErr != nil {
		if errors.Is(driveErr(readErr, dir), ErrDriveGone) {
			return ErrDriveGone
		}
		// The rest of the part can't be read, so everything in it is lost.
		for pos < p.End {
			ln := min(int64(BlockSize), p.End-pos)
			for _, s := range cur.next(int(ln)) {
				v.add(s.file, Damaged)
			}
			pos += ln
		}
	}
	return nil
}

// comparer checks blocks against the files on this computer.
type comparer struct {
	ix    *Index
	local string
	v     *Verdict
	buf   []byte
	f     *os.File
	open  int
}

func (c *comparer) close() {
	if c.f != nil {
		c.f.Close()
		c.f = nil
	}
}

func (c *comparer) path(i int) string {
	return filepath.Join(c.local, filepath.FromSlash(c.ix.Files[i].Path))
}

func (c *comparer) block(data []byte, segs []segment) {
	if c.local == "" {
		return
	}
	if c.buf == nil {
		c.buf = make([]byte, BlockSize)
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, smallFiles)
	for _, s := range segs {
		f := c.ix.Files[s.file]
		if c.v.known(s.file) {
			continue
		}
		if s.off == 0 && int64(s.n) == f.Size {
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer func() { <-sem; wg.Done() }()
				file, err := openSized(c.path(s.file), f.Size)
				if err == nil {
					_, err = io.ReadFull(file, c.buf[s.at:s.at+s.n])
					file.Close()
				}
				c.judge(s, data, err)
			}()
			continue
		}
		if c.f == nil || c.open != s.file {
			c.close()
			file, err := openSized(c.path(s.file), f.Size)
			if err != nil {
				c.judge(s, data, err)
				continue
			}
			c.f, c.open = file, s.file
		}
		_, err := c.f.ReadAt(c.buf[s.at:s.at+s.n], s.off)
		if err == io.EOF && s.off+int64(s.n) == f.Size {
			err = nil
		}
		c.judge(s, data, err)
	}
	wg.Wait()
}

func (c *comparer) judge(s segment, data []byte, err error) {
	switch {
	case errors.Is(err, os.ErrNotExist):
		c.v.add(s.file, Missing)
	case err != nil || !bytes.Equal(data[s.at:s.at+s.n], c.buf[s.at:s.at+s.n]):
		c.v.add(s.file, Changed)
	}
}

// Extra counts files in the local folder that the package doesn't have.
func Extra(ctx context.Context, ix *Index, local string) int {
	fold := func(s string) string {
		if runtime.GOOS == "windows" {
			return strings.ToLower(s)
		}
		return s
	}
	have := make(map[string]bool, len(ix.Files))
	for _, f := range ix.Files {
		have[fold(f.Path)] = true
	}
	n := 0
	_ = filepath.WalkDir(local, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if rel, err := filepath.Rel(local, p); err == nil && !have[fold(filepath.ToSlash(rel))] {
			n++
		}
		return nil
	})
	return n
}
