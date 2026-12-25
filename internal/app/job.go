package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"epiccarryon/internal/drives"
	"epiccarryon/internal/epic"
	"epiccarryon/internal/pack"
)

// Job states shown by the interface.
const (
	stPreparing = "preparing"
	stCopying   = "copying"
	stVerifying = "verifying"
	stPaused    = "paused"
	stNeedDrive = "needDrive"
	stClose     = "close" // the launcher has to be closed
	stFinishing = "finishing"
	stDone      = "done"
	stError     = "error"
	stCancelled = "cancelled"
)

type jobPart struct {
	N     int    `json:"n"`
	Drive string `json:"drive"`
	Label string `json:"label"`
	Size  int64  `json:"size"`
}

type jobGame struct {
	AppID string    `json:"appid"`
	Set   string    `json:"set"`
	Name  string    `json:"name"`
	Size  int64     `json:"size"`
	State string    `json:"state"` // wait, active, done, bad
	Parts []jobPart `json:"parts"`
}

// Snapshot is the full state of a transfer, sent to the interface about ten times a second.
type Snapshot struct {
	ID        int       `json:"id"`
	Kind      string    `json:"kind"` // send, receive, verify
	State     string    `json:"state"`
	Error     string    `json:"error,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Games     []jobGame `json:"games"`
	Current   int       `json:"current"`
	Done      int64     `json:"done"`
	Total     int64     `json:"total"`
	Stored    int64     `json:"stored"`
	Speed     float64   `json:"speed"` // game data per second
	Wire      float64   `json:"wire"`  // the same on the USB drive, where data may be compressed
	Peak      float64   `json:"peak"`
	ETA       float64   `json:"eta"`
	Elapsed   float64   `json:"elapsed"`
	Recent    []string  `json:"recent"`
	Files     int       `json:"files"`
	FileTotal int       `json:"fileTotal"`
	Part      int       `json:"part"`
	Drive     string    `json:"drive"`
	Label     string    `json:"label"`
	NeedLeft  int64     `json:"needLeft,omitempty"`
	CanFree   bool      `json:"canFree,omitempty"`
	Reason    string    `json:"reason,omitempty"` // close: game, download, epic, manual; finishing: confirm
	Restart   bool      `json:"restart,omitempty"`
	Library   string    `json:"library,omitempty"`
	Kept      []string  `json:"kept,omitempty"`    // folders with replaced files that differed
	Skipped   int       `json:"skipped,omitempty"` // links that were not copied
	Manual    []string  `json:"manual,omitempty"`  // game folders the user has to point the launcher to

	Verify       bool     `json:"verify,omitempty"`   // send: read the drive back afterwards
	Checked      int64    `json:"checked"`            // bytes verified
	CheckedFiles int      `json:"checkedFiles"`       //
	CanSkip      bool     `json:"canSkip,omitempty"`  // everything is copied, only the check is left
	Verified     bool     `json:"verified,omitempty"` // send: the check passed
	Verdict      *verdict `json:"verdict,omitempty"`  // verify: the result
}

type problem struct {
	Path string      `json:"path"`
	Why  pack.Reason `json:"why"`
}

type verdict struct {
	Compared bool      `json:"compared"` // false: the game isn't here, only checksums were checked
	Damaged  int       `json:"damaged"`
	Changed  int       `json:"changed"`
	Missing  int       `json:"missing"`
	Extra    int       `json:"extra"`
	List     []problem `json:"list"`
}

func (s *Snapshot) active() bool {
	return s != nil && s.State != stDone && s.State != stError && s.State != stCancelled
}

type job struct {
	app    *App
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	s       Snapshot
	resume  chan struct{} // non-nil while paused
	from    string        // state to return to after a pause
	paused  time.Duration
	pauseAt time.Time
	started time.Time
	pick    chan string // drive chosen by the user
	skip    chan struct{}
	force   chan struct{} // close the launcher although it is downloading
	used    []string      // package folders already read (receive)
}

func (j *job) set(f func(s *Snapshot)) {
	j.mu.Lock()
	f(&j.s)
	j.mu.Unlock()
	j.app.poke()
}

func (j *job) snapshot() Snapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.s
	s.Games = make([]jobGame, len(j.s.Games))
	for i, g := range j.s.Games {
		g.Parts = slices.Clone(g.Parts)
		s.Games[i] = g
	}
	s.Recent = slices.Clone(j.s.Recent)
	s.Kept = slices.Clone(j.s.Kept)
	s.Manual = slices.Clone(j.s.Manual)
	return s
}

// pause bookkeeping ---------------------------------------------------------

func (j *job) hold() { // caller holds mu
	if j.pauseAt.IsZero() {
		j.pauseAt = time.Now()
	}
}
func (j *job) release() { // caller holds mu
	if !j.pauseAt.IsZero() {
		j.paused += time.Since(j.pauseAt)
		j.pauseAt = time.Time{}
	}
}

func (j *job) pause() {
	j.mu.Lock()
	if (j.s.State == stCopying || j.s.State == stVerifying) && j.resume == nil {
		j.resume, j.from = make(chan struct{}), j.s.State
		j.s.State, j.s.Speed, j.s.Wire = stPaused, 0, 0
		j.hold()
	}
	j.mu.Unlock()
	j.app.poke()
}

func (j *job) unpause() {
	j.mu.Lock()
	if j.resume != nil {
		close(j.resume)
		j.resume = nil
		if j.s.State == stPaused {
			j.s.State = j.from
		}
		j.release()
	}
	j.mu.Unlock()
	j.app.poke()
}

func (j *job) gate(ctx context.Context) error {
	j.mu.Lock()
	ch := j.resume
	j.mu.Unlock()
	if ch == nil {
		return nil
	}
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (j *job) hooks() pack.Hooks {
	return pack.Hooks{
		Gate: j.gate,
		Moved: func(raw, stored int64) {
			slow(raw)
			j.mu.Lock()
			j.s.Done += raw
			j.s.Stored += stored
			j.mu.Unlock()
		},
		Files: func(names []string, done int) {
			j.mu.Lock()
			j.s.Files += done
			j.show(names)
			j.mu.Unlock()
		},
	}
}

func (j *job) show(names []string) { // caller holds mu
	for _, n := range names {
		if l := len(j.s.Recent); l == 0 || j.s.Recent[l-1] != n {
			j.s.Recent = append(j.s.Recent, n)
		}
	}
	if l := len(j.s.Recent); l > 6 {
		j.s.Recent = slices.Clone(j.s.Recent[l-6:])
	}
}

func (j *job) verifyHooks() pack.Hooks {
	return pack.Hooks{
		Gate: j.gate,
		Moved: func(raw, _ int64) {
			slow(raw)
			j.mu.Lock()
			j.s.Checked += raw
			j.mu.Unlock()
		},
		Files: func(names []string, done int) {
			j.mu.Lock()
			j.s.CheckedFiles += done
			j.show(names)
			j.mu.Unlock()
		},
	}
}

// phase measures copying and checking separately, because drives read faster than they write.
type phase struct {
	last int64
	secs float64
	slow float64
}

func (p *phase) step(total int64, dt float64) (speed float64) {
	speed = float64(total-p.last) / dt
	p.last = total
	p.secs += dt
	p.slow += (speed - p.slow) * min(1, dt/12)
	return speed
}

// rate is a steady estimate, or other when this phase hasn't run long enough.
func (p *phase) rate(other float64) float64 {
	if p.secs < 1.5 {
		return other
	}
	return (p.slow + float64(p.last)/p.secs) / 2
}

// meter turns byte counts into speed and time left.
func (j *job) meter(stop <-chan struct{}) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	var fast, wire, wired float64
	var copying, checking phase
	at := time.Now()
	awake := time.Time{}
	was := ""
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			if now.Sub(awake) > 30*time.Second {
				keepAwake()
				awake = now
			}
			dt := now.Sub(at).Seconds()
			at = now
			j.mu.Lock()
			state := j.s.State
			if (state == stCopying || state == stVerifying) && dt > 0 {
				var v float64
				if state == stCopying {
					v = copying.step(j.s.Done, dt)
				} else {
					v = checking.step(j.s.Checked, dt)
				}
				w := v
				if state == stCopying {
					w = (float64(j.s.Stored) - wired) / dt
					wired = float64(j.s.Stored)
				}
				if state != was {
					fast, wire = 0, 0
				}
				fast += (v - fast) * min(1, dt/1.5)
				wire += (w - wire) * min(1, dt/1.5)
				j.s.Speed, j.s.Wire = fast, max(0, wire)
				j.s.Elapsed = (time.Since(j.started) - j.paused).Seconds()
				if j.s.Elapsed > 2 {
					j.s.Peak = max(j.s.Peak, fast)
				}
				cr := copying.rate(checking.rate(0))
				vr := checking.rate(cr)
				j.s.ETA = 0
				if cr > 1 && vr > 1 {
					if j.s.Kind != "verify" {
						j.s.ETA = float64(j.s.Total-j.s.Done) / cr
					}
					if j.s.Verify || j.s.Kind == "verify" {
						j.s.ETA += float64(j.s.Total-j.s.Checked) / vr
					}
				}
			} else {
				fast, wire, j.s.Speed, j.s.Wire = 0, 0, 0, 0
			}
			was = state
			j.mu.Unlock()
			j.app.poke()
		}
	}
}

func (a *App) startJob(kind string, run func(j *job) error) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.job != nil {
		if s := a.job.snapshot(); s.active() {
			return 0, errors.New("busy")
		}
	}
	a.jobSeq++
	ctx, cancel := context.WithCancel(context.Background())
	j := &job{app: a, ctx: ctx, cancel: cancel, started: time.Now(), pick: make(chan string), skip: make(chan struct{}, 1), force: make(chan struct{}, 1)}
	j.s = Snapshot{ID: a.jobSeq, Kind: kind, State: stPreparing, Games: []jobGame{}, Recent: []string{}}
	a.job = j
	go func() {
		stop := make(chan struct{})
		go j.meter(stop)
		err := run(j)
		close(stop)
		cancel()
		j.set(func(s *Snapshot) {
			s.Speed, s.Wire, s.ETA, s.CanSkip = 0, 0, 0, false
			switch {
			case err == nil:
				s.State = stDone
			case errors.Is(err, context.Canceled):
				s.State = stCancelled
			default:
				s.State = stError
				s.Error, s.Detail = errorCode(err)
			}
		})
	}()
	return j.s.ID, nil
}

func errorCode(err error) (code, detail string) {
	for _, e := range []error{pack.ErrCorrupt, pack.ErrChanged, pack.ErrFormat, pack.ErrUnsafePath, pack.ErrNoSpace,
		pack.ErrDriveGone, pack.ErrNothingHere, errBusyGame, errNoGame, errNoFolder, errNoPackage} {
		if errors.Is(err, e) {
			return e.Error(), ""
		}
	}
	if errors.Is(err, errBadDrive) {
		_, detail, _ = strings.Cut(err.Error(), ": ")
		return errBadDrive.Error(), detail
	}
	if errors.Is(err, os.ErrPermission) {
		return "permission", err.Error()
	}
	return "other", err.Error()
}

var (
	errBadDrive  = errors.New("bad_drive") // the drive gave back something else than was written
	errBusyGame  = errors.New("game_busy")
	errNoGame    = errors.New("no_game")
	errNoFolder  = errors.New("no_folder")
	errNoPackage = errors.New("no_package")
)

// send: Epic -> drives ------------------------------------------------------

type sendRequest struct {
	AppIDs   []string `json:"appids"`
	Drives   []string `json:"drives"`
	Compress bool     `json:"compress"`
	WithApp  bool     `json:"withApp"`
	Verify   bool     `json:"verify"`
}

const (
	reserve = 24 << 20
	minPart = 32 << 20
)

func freeOn(root string) int64 { f, _ := space(root); return f }

func (a *App) send(j *job, req sendRequest) error {
	all := a.epic().Games
	var games []epic.Game
	for _, id := range req.AppIDs {
		i := slices.IndexFunc(all, func(g epic.Game) bool { return g.ID == id })
		if i < 0 {
			return errNoGame
		}
		if !all[i].Complete {
			return errBusyGame
		}
		games = append(games, all[i])
	}
	if len(games) == 0 {
		return errNoGame
	}
	j.set(func(s *Snapshot) {
		for _, g := range games {
			s.Games = append(s.Games, jobGame{AppID: g.ID, Name: g.Name, Size: max(0, a.sizeOf(g)), State: "wait", Parts: []jobPart{}})
		}
	})

	type item struct {
		ix   *pack.Index
		root string
		game epic.Game
	}
	var items []item
	for i, g := range games {
		ix, root, err := pack.BuildIndex(j.ctx, g, func(n string) {
			j.mu.Lock()
			j.s.FileTotal++
			j.s.Recent = append(j.s.Recent[max(0, len(j.s.Recent)-5):len(j.s.Recent):len(j.s.Recent)], n)
			j.mu.Unlock()
		})
		if err != nil {
			return err
		}
		items = append(items, item{ix, root, g})
		j.set(func(s *Snapshot) {
			s.Games[i].Set, s.Games[i].Size = ix.Set, ix.Size
			s.Skipped += len(ix.Skipped)
			s.Total += ix.Size
		})
	}
	j.mu.Lock()
	j.s.FileTotal, j.s.Recent = 0, []string{}
	for _, it := range items {
		j.s.FileTotal += it.ix.FileCount
	}
	j.started, j.paused = time.Now(), 0
	j.mu.Unlock()

	// Remember volumes, not letters: the second stick often shows up under the same letter.
	chosen := map[string]drives.Drive{}
	var orderIDs []string
	for _, d := range drives.List() {
		if slices.Contains(req.Drives, d.Path) {
			chosen[d.Path] = d
		}
	}
	for _, p := range req.Drives {
		if d, ok := chosen[p]; ok {
			orderIDs = append(orderIDs, d.ID())
		}
	}
	touched := map[string]bool{}
	j.set(func(s *Snapshot) { s.Verify = req.Verify })

	// Finished parts are read back as late as possible, but before their drive may be unplugged.
	// A stick with a faked capacity overwrites old data with new, which only shows at the end.
	type check struct {
		game         int
		part         pack.Part
		dir          string
		drive, label string
	}
	var pending []check
	flush := func(ctx context.Context) (first error) {
		bad := map[int]bool{}
		for ; len(pending) > 0; pending = pending[1:] {
			c := pending[0]
			if bad[c.game] {
				continue
			}
			it := items[c.game]
			j.set(func(s *Snapshot) {
				s.State, s.Current, s.Part, s.Drive, s.Label = stVerifying, c.game, c.part.Part, c.drive, c.label
			})
			v := pack.NewVerdict(it.ix)
			err := pack.VerifyPart(ctx, it.ix, it.root, c.dir, c.part, j.verifyHooks(), v)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err == nil && len(v.Files(pack.Damaged)) > 0 {
				err = fmt.Errorf("%w: %s", errBadDrive, strings.TrimSpace(c.label+" ("+strings.TrimSuffix(c.drive, `\`)+")"))
			} else if err == nil && len(v.Files(pack.Changed))+len(v.Files(pack.Missing)) > 0 {
				err = pack.ErrChanged
			}
			if err == nil {
				continue
			}
			bad[c.game] = true
			for _, f := range pack.Scan(roots()) { // a package that can't be trusted must not stay
				if f.Set == it.ix.Set {
					_ = pack.Remove(f.Dir)
				}
			}
			j.set(func(s *Snapshot) { s.Games[c.game].State = "bad" })
			if first == nil {
				first = err
			}
		}
		return first
	}

	for i, it := range items {
		tried := map[string]bool{}
		next := func(ctx context.Context, part int, left int64) (string, error) {
			d, err := j.nextDrive(ctx, &orderIDs, tried, part, left, func() error {
				err := flush(ctx)
				j.set(func(s *Snapshot) { s.Current = i })
				return err
			})
			if err != nil {
				return "", err
			}
			touched[d.ID()] = true
			j.set(func(s *Snapshot) {
				s.State, s.Current, s.Part, s.Drive, s.Label = stCopying, i, part, d.Path, d.Label
			})
			return d.Path, nil
		}
		j.set(func(s *Snapshot) { s.Current, s.Games[i].State = i, "active" })
		h := j.hooks()
		h.NextDrive = next
		h.PartDone = func(p pack.Part, drive string) {
			j.set(func(s *Snapshot) {
				s.Games[i].Parts = append(s.Games[i].Parts, jobPart{N: p.Part, Drive: drive, Label: s.Label, Size: p.Stored})
				if req.Verify {
					pending = append(pending, check{i, p, pack.SetDir(drive, it.ix.Info), drive, s.Label})
				}
			})
		}
		dirs, err := pack.Export(j.ctx, it.ix, it.root, pack.ExportOptions{
			Compress: req.Compress, Cover: a.artwork(it.game, tall), Hero: a.artwork(it.game, wide),
			Free: freeOn, Reserve: reserve, MinPart: minPart,
		}, h)
		if err != nil {
			for _, d := range dirs {
				_ = pack.Remove(d)
			}
			return err
		}
		j.set(func(s *Snapshot) { s.Games[i].State = "done" })
	}
	if req.WithApp {
		j.set(func(s *Snapshot) { s.State = stFinishing })
		for _, d := range drives.List() {
			if touched[d.ID()] {
				copySelf(d.Path)
			}
		}
	}
	if !req.Verify {
		return nil
	}
	ctx, cancel := context.WithCancel(j.ctx)
	defer cancel()
	select { // forget clicks from earlier
	case <-j.skip:
	default:
	}
	go func() {
		select {
		case <-j.skip:
			cancel()
			j.unpause()
		case <-ctx.Done():
		}
	}()
	j.set(func(s *Snapshot) { s.CanSkip = true })
	err := flush(ctx)
	if err != nil && ctx.Err() != nil && j.ctx.Err() == nil {
		return nil // the user skipped the rest of the check; the packages stay
	}
	j.set(func(s *Snapshot) { s.Verified = err == nil })
	return err
}

// nextDrive prefers the drives picked at the start and asks the user once they are full.
func (j *job) nextDrive(ctx context.Context, orderIDs *[]string, tried map[string]bool, part int, left int64,
	beforeSwap func() error) (drives.Drive, error) {
	now := map[string]drives.Drive{}
	for _, d := range drives.List() {
		now[d.ID()] = d
	}
	var fits, any []drives.Drive
	for _, id := range *orderIDs {
		d, ok := now[id]
		if !ok || tried[id] || d.Free-reserve < min(minPart, left) {
			continue
		}
		any = append(any, d)
		if d.Free-reserve-minPart > left+left/50000 {
			fits = append(fits, d)
		}
	}
	take := func(d drives.Drive) (drives.Drive, error) { tried[d.ID()] = true; return d, nil }
	if len(fits) > 0 { // whole rest on one drive: use the fullest one that still has room
		slices.SortStableFunc(fits, func(a, b drives.Drive) int { return int(min(1, max(-1, a.Free-b.Free))) })
		return take(fits[0])
	}
	if len(any) > 0 {
		return take(any[0])
	}

	if err := beforeSwap(); err != nil {
		return drives.Drive{}, err
	}
	j.set(func(s *Snapshot) {
		s.State, s.Part, s.NeedLeft, s.Speed, s.Wire = stNeedDrive, part, left, 0, 0
		j.hold()
	})
	defer j.set(func(s *Snapshot) { s.NeedLeft = 0; j.release() })
	for {
		select {
		case p := <-j.pick:
			for _, d := range drives.List() {
				if d.Path == p && !d.System && d.Free-reserve >= min(minPart, left) {
					if !slices.Contains(*orderIDs, d.ID()) {
						*orderIDs = append(*orderIDs, d.ID())
					}
					return take(d)
				}
			}
		case <-ctx.Done():
			return drives.Drive{}, ctx.Err()
		}
	}
}

// copySelf puts the program next to the packages, so the other computer can start it from the stick.
func copySelf(root string) {
	if runtime.GOOS != "windows" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	src, err := os.Open(exe)
	if err != nil {
		return
	}
	defer src.Close()
	to := filepath.Join(root, pack.Folder, "EpicCarryOn.exe")
	if a, err := os.Stat(to); err == nil {
		if b, err := src.Stat(); err == nil && os.SameFile(a, b) {
			return
		}
	}
	dst, err := os.Create(to)
	if err != nil {
		return
	}
	_, err = io.Copy(dst, src)
	if e := dst.Sync(); err == nil {
		err = e
	}
	if e := dst.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(to)
	}
}

// receive: drives -> Epic ---------------------------------------------------

type receiveRequest struct {
	Sets    []string `json:"sets"`
	Library string   `json:"library"`
	Restart bool     `json:"restart"`
	Delete  bool     `json:"delete"`
}

func roots() []string {
	var out []string
	for _, d := range drives.List() {
		out = append(out, d.Path)
	}
	return out
}

func labelOf(path string) (string, string) {
	for _, d := range drives.List() {
		if rel, err := filepath.Rel(d.Path, path); err == nil && filepath.IsLocal(rel) {
			return d.Path, d.Label
		}
	}
	return "", ""
}

func (a *App) receive(j *job, req receiveRequest) (err error) {
	a.Recover()
	e := a.epic()
	in := e.Install
	target := req.Library
	if !slices.Contains(e.Folders, target) {
		return errNoFolder
	}
	installed, taken := map[string]epic.Game{}, map[string]string{}
	for _, g := range e.Games {
		installed[g.ID] = g
		taken[strings.ToLower(g.Dir)] = g.ID
	}
	found := pack.Scan(roots())
	type item struct {
		ix  *pack.Index
		dir string // the game's folder
	}
	var items []item
	need := map[string]int64{}
	for _, set := range req.Sets {
		i := slices.IndexFunc(found, func(f pack.Found) bool { return f.Set == set })
		if i < 0 {
			return errNoPackage
		}
		ix, err := pack.LoadIndex(found[i].Dir)
		if err != nil {
			return err
		}
		it := item{ix, filepath.Join(target, ix.InstallDir)}
		if g, ok := installed[ix.AppID]; ok { // it is updated where it is
			it.dir = g.Dir
		}
		for n := 2; ; n++ { // another game may use a folder of the same name
			if id, ok := taken[strings.ToLower(it.dir)]; !ok || id == ix.AppID {
				break
			}
			it.dir = filepath.Join(target, fmt.Sprintf("%s (%d)", ix.InstallDir, n))
		}
		taken[strings.ToLower(it.dir)] = ix.AppID
		need[filepath.Dir(it.dir)] += ix.Size + int64(ix.FileCount)*4096
		items = append(items, it)
		j.set(func(s *Snapshot) {
			s.Games = append(s.Games, jobGame{AppID: ix.AppID, Set: ix.Set, Name: ix.Name, Size: ix.Size, State: "wait", Parts: []jobPart{}})
			s.Total += ix.Size
			s.FileTotal += ix.FileCount
			s.Library = filepath.Dir(it.dir)
		})
	}
	if len(items) == 0 {
		return errNoPackage
	}
	for folder, n := range need {
		if free := freeOn(folder); free > 0 && free < n+100<<20 {
			return pack.ErrNoSpace
		}
	}
	j.mu.Lock()
	j.started, j.paused = time.Now(), 0
	j.mu.Unlock()

	var staged []*pack.Staging
	defer func() {
		if err != nil {
			for _, s := range staged {
				s.Discard()
			}
		}
	}()
	for i, it := range items {
		j.mu.Lock()
		j.used = nil
		j.mu.Unlock()
		j.set(func(s *Snapshot) { s.Current, s.Games[i].State, s.Library = i, "active", filepath.Dir(it.dir) })
		h := j.hooks()
		h.NextPart = func(ctx context.Context, part int, pos int64) (string, pack.Part, error) {
			dir, p, err := j.waitPart(ctx, it.ix.Set, part, pos)
			if err != nil {
				return "", p, err
			}
			drive, label := labelOf(dir)
			j.set(func(s *Snapshot) { s.State, s.Part, s.Drive, s.Label = stCopying, p.Part, drive, label })
			return dir, p, nil
		}
		h.PartDone = func(p pack.Part, dir string) {
			drive, label := labelOf(dir)
			j.set(func(s *Snapshot) {
				j.used = append(j.used, dir)
				s.Games[i].Parts = append(s.Games[i].Parts, jobPart{N: p.Part, Drive: drive, Label: label, Size: p.Stored})
			})
		}
		st, err := pack.Unpack(j.ctx, it.ix, it.dir, h)
		if err != nil {
			return err
		}
		staged = append(staged, st)
		j.set(func(s *Snapshot) { s.Games[i].State = "done" })
	}

	restart := req.Restart && in.Exe != ""
	if restart && epic.Running() {
		if restart, err = j.closeLauncher(e); err != nil {
			return err
		}
	}
	j.set(func(s *Snapshot) { s.State, s.Reason = stFinishing, "" })
	for i, st := range staged {
		kept, err := st.Commit(func() error {
			err := in.Register(items[i].ix.Records, st.Game, cacheDir("backup"))
			if errors.Is(err, epic.ErrNoManifest) || errors.Is(err, epic.ErrNoLauncher) {
				j.set(func(s *Snapshot) { s.Manual = append(s.Manual, st.Game) })
				return nil // the files are good; the launcher picks them up when told where they are
			}
			return err
		})
		if err != nil {
			return err
		}
		if kept != "" {
			j.set(func(s *Snapshot) { s.Kept = append(s.Kept, kept) })
		}
	}
	if req.Delete {
		for _, f := range pack.Scan(roots()) {
			if slices.Contains(req.Sets, f.Set) {
				_ = pack.Remove(f.Dir)
			}
		}
	}
	if restart {
		_ = epic.Start(in)
	} else if epic.Running() {
		j.set(func(s *Snapshot) { s.Restart = true })
	}
	if restart && in.Kind == epic.V2 {
		// The new launcher strikes out installs it doesn't like while it starts.
		j.set(func(s *Snapshot) { s.Reason = "confirm" })
		select {
		case <-time.After(confirmFor):
		case <-j.ctx.Done():
		}
		for _, st := range staged {
			if !in.Listed(st.Index.AppID, st.Game) {
				j.set(func(s *Snapshot) {
					if !slices.Contains(s.Manual, st.Game) {
						s.Manual = append(s.Manual, st.Game)
					}
				})
			}
		}
	}
	return nil
}

var confirmFor = 9 * time.Second

// verify: drives <-> files on this computer ------------------------------------

func (a *App) verify(j *job, set string) error {
	found := pack.Scan(roots())
	i := slices.IndexFunc(found, func(f pack.Found) bool { return f.Set == set })
	if i < 0 {
		return errNoPackage
	}
	ix, err := pack.LoadIndex(found[i].Dir)
	if err != nil {
		return err
	}
	local := ""
	for _, g := range a.epic().Games {
		if g.ID == ix.AppID {
			local = g.Dir
			if real, err := filepath.EvalSymlinks(local); err == nil {
				local = real
			}
		}
	}
	j.set(func(s *Snapshot) {
		s.Games = []jobGame{{AppID: ix.AppID, Set: ix.Set, Name: ix.Name, Size: ix.Size, State: "active", Parts: []jobPart{}}}
		s.Total, s.FileTotal = ix.Size, ix.FileCount
	})
	j.mu.Lock()
	j.started, j.paused = time.Now(), 0
	j.mu.Unlock()
	v := pack.NewVerdict(ix)
	for num, pos := 1, int64(0); ; num++ {
		dir, p, err := j.waitPart(j.ctx, set, num, pos)
		if err != nil {
			return err
		}
		drive, label := labelOf(dir)
		j.set(func(s *Snapshot) { s.State, s.Part, s.Drive, s.Label = stVerifying, p.Part, drive, label })
		if err := pack.VerifyPart(j.ctx, ix, local, dir, p, j.verifyHooks(), v); err != nil {
			return err
		}
		if pos = p.End; pos >= ix.Size {
			break
		}
		if p.Last {
			return pack.ErrCorrupt
		}
	}
	out := &verdict{Compared: local != "", List: []problem{}}
	for _, r := range []struct {
		why pack.Reason
		n   *int
	}{{pack.Damaged, &out.Damaged}, {pack.Changed, &out.Changed}, {pack.Missing, &out.Missing}} {
		files := v.Files(r.why)
		*r.n = len(files)
		for _, f := range files[:min(len(files), 8-len(out.List))] {
			out.List = append(out.List, problem{f, r.why})
		}
	}
	if local != "" {
		out.Extra = pack.Extra(j.ctx, ix, local)
	}
	j.set(func(s *Snapshot) {
		s.Verdict = out
		s.Games[0].State = "done"
	})
	return nil
}

// waitPart finds the part that starts at pos, waiting for its drive when it isn't plugged in.
func (j *job) waitPart(ctx context.Context, set string, part int, pos int64) (string, pack.Part, error) {
	asked := false
	defer func() {
		if asked {
			j.set(func(s *Snapshot) { s.CanFree = false; j.release() })
		}
	}()
	for {
		canFree := false
		for _, f := range pack.Scan(roots()) {
			if f.Set != set {
				continue
			}
			for _, p := range f.Parts {
				if p.Start == pos {
					return f.Dir, p, nil
				}
			}
			canFree = canFree || j.wasUsed(f)
		}
		asked = true
		j.set(func(s *Snapshot) {
			s.State, s.Part, s.CanFree, s.Speed, s.Wire = stNeedDrive, part, canFree, 0, 0
			j.hold()
		})
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return "", pack.Part{}, ctx.Err()
		}
	}
}

func (j *job) wasUsed(f pack.Found) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Contains(j.used, f.Dir)
}

// freeUsed deletes parts that were already unpacked, so a single stick can make another trip.
func (j *job) freeUsed() error {
	s := j.snapshot()
	if s.Kind != "receive" || s.State != stNeedDrive {
		return errors.New("busy")
	}
	set := s.Games[s.Current].Set
	for _, f := range pack.Scan(roots()) {
		if f.Set == set && j.wasUsed(f) {
			if err := pack.Remove(f.Dir); err != nil {
				return err
			}
		}
	}
	return nil
}

// closeLauncher ends the Epic Games Launcher. It reads its list of games only when it starts and
// may rewrite the file while it runs, so new records have to be added in between. It returns false
// when the user decides not to wait.
func (j *job) closeLauncher(e epicState) (bool, error) {
	wait := func(d time.Duration) (skipped bool, err error) {
		select {
		case <-j.skip:
			return true, nil
		case <-j.ctx.Done():
			return false, j.ctx.Err()
		case <-time.After(d):
			return false, nil
		}
	}
	for _, ch := range []chan struct{}{j.skip, j.force} { // forget clicks from earlier
		select {
		case <-ch:
		default:
		}
	}
	ask := func(reason string) { j.set(func(s *Snapshot) { s.State, s.Reason = stClose, reason }) }
	var dirs []string
	for _, g := range e.Games {
		dirs = append(dirs, g.Dir)
	}
	for epic.GameRunning(dirs) { // the launcher syncs saves once the game has ended
		ask("game")
		if skip, err := wait(time.Second); skip || err != nil {
			return false, err
		}
	}
	for forced := false; !forced && e.Install.Downloading() && epic.Running(); {
		ask("download")
		select {
		case <-j.force:
			forced = true
		default:
			if skip, err := wait(300 * time.Millisecond); skip || err != nil {
				return false, err
			}
		}
	}
	ask("epic")
	epic.Close(e.Install)
	killed := false
	for t := time.Now(); epic.Running(); {
		// Closing the window only sends the launcher to the tray, so it has to be ended there.
		if !killed && time.Since(t) > 4*time.Second {
			killed = true
			epic.Kill(e.Install)
		}
		if time.Since(t) > 20*time.Second {
			ask("manual")
		}
		if skip, err := wait(300 * time.Millisecond); skip || err != nil {
			return false, err
		}
	}
	_, err := wait(time.Second)
	return true, err
}
