// Package app glues the engine to the interface: a small HTTP API on the loopback address.
package app

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"epiccarryon/internal/drives"
	"epiccarryon/internal/epic"
	"epiccarryon/internal/pack"
)

type Settings struct {
	Folder   string `json:"folder"` // folder for games given by hand
	Lang     string `json:"lang"`
	Bytes    bool   `json:"bytes"` // show speeds in MB/s instead of Mb/s
	Compress bool   `json:"compress"`
	WithApp  bool   `json:"withApp"`
	Verify   bool   `json:"verify"`
	Restart  bool   `json:"restart"`
	Delete   bool   `json:"delete"`
}

type App struct {
	Version string
	Pick    func() string // native folder dialog, may be nil
	Second  bool          // another copy of the program is already running

	recoverOnce sync.Once

	token string
	host  string
	ui    fs.FS

	mu       sync.Mutex
	settings Settings
	job      *job
	jobSeq   int
	wake     map[chan struct{}]bool

	watchers atomic.Int32
	seen     atomic.Int64

	sizes sizes
	art   artCache
}

func New(ui fs.FS, version string) *App {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	a := &App{Version: version, ui: ui, token: hex.EncodeToString(b), wake: map[chan struct{}]bool{}}
	a.settings = Settings{Compress: true, WithApp: true, Verify: true, Restart: true}
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &a.settings)
	}
	a.seen.Store(time.Now().Unix())
	return a
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "EpicCarryOn", "settings.json")
}

// cacheDir is a folder for things that can be made again or that nobody misses.
func cacheDir(sub string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "EpicCarryOn", sub)
}

func (a *App) saveSettings(s Settings) {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	if p := settingsPath(); p != "" {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if b, err := json.MarshalIndent(s, "", "  "); err == nil {
			_ = os.WriteFile(p, b, 0o644)
		}
	}
}

func (a *App) config() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings
}

// epicState is what the launcher on this computer knows.
type epicState struct {
	Install epic.Install
	Games   []epic.Game
	Folders []string
}

func (a *App) epic() epicState {
	in := epic.Find()
	games := in.Games()
	return epicState{in, games, in.Folders(games, a.config().Folder)}
}

// Recover undoes installs that a crash or power cut interrupted. It must not run next to
// another instance, whose unfinished install would look the same.
func (a *App) Recover() {
	if a.Second {
		return
	}
	a.recoverOnce.Do(func() {
		for _, f := range a.epic().Folders {
			pack.Recover(f)
		}
	})
}

// Busy reports whether a transfer is running.
func (a *App) Busy() bool {
	a.mu.Lock()
	j := a.job
	a.mu.Unlock()
	if j == nil {
		return false
	}
	s := j.snapshot()
	return s.active()
}

// Idle returns how long no window has been connected.
func (a *App) Idle() time.Duration {
	if a.watchers.Load() > 0 || a.Busy() {
		return 0
	}
	return time.Since(time.Unix(a.seen.Load(), 0))
}

// Listen starts the server and returns the address to open.
func (a *App) Listen() (string, error) {
	port := "0"
	if p := os.Getenv("EPICCARRYON_PORT"); p != "" {
		port = p
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		return "", err
	}
	a.host = l.Addr().String()
	srv := &http.Server{Handler: a.routes(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(l) }()
	go a.Recover()
	return "http://" + a.host + "/?t=" + a.token, nil
}

func (a *App) poke() {
	a.mu.Lock()
	for ch := range a.wake {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	a.mu.Unlock()
}

const cookie = "epiccarryon"

// guard keeps other programs and web pages away from the API: only the window that was opened
// with the secret address gets the cookie, and the Host check stops DNS rebinding.
func (a *App) guard(next http.Handler) http.Handler {
	ok := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(a.token)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if r.Host != a.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" && ok(r.URL.Query().Get("t")) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: a.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else if c, err := r.Cookie(cookie); err != nil || !ok(c.Value) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodPost && r.Header.Get("X-EpicCarryOn") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	code, detail := errorCode(err)
	if err.Error() == "busy" {
		code, detail = "busy", ""
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "detail": detail})
}

func body[T any](w http.ResponseWriter, r *http.Request) (T, bool) {
	var v T
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&v); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return v, false
	}
	return v, true
}

func (a *App) routes() http.Handler {
	m := http.NewServeMux()
	m.Handle("GET /", http.FileServerFS(a.ui))
	m.HandleFunc("GET /api/state", a.getState)
	m.HandleFunc("GET /api/drives", a.getDrives)
	m.HandleFunc("GET /api/events", a.getEvents)
	m.HandleFunc("GET /api/cover/{appid}", a.getCover)
	m.HandleFunc("GET /api/package-cover/{set}", a.getPackageCover)
	m.HandleFunc("GET /api/hero/{appid}", a.getCover)
	m.HandleFunc("GET /api/package-hero/{set}", a.getPackageCover)

	m.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		if s, ok := body[Settings](w, r); ok {
			a.saveSettings(s)
			reply(w, true)
		}
	})
	m.HandleFunc("POST /api/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		p := ""
		if a.Pick != nil {
			p = a.Pick()
		}
		reply(w, map[string]string{"path": p})
	})
	m.HandleFunc("POST /api/send", func(w http.ResponseWriter, r *http.Request) {
		if req, ok := body[sendRequest](w, r); ok {
			id, err := a.startJob("send", func(j *job) error { return a.send(j, req) })
			if err != nil {
				fail(w, err)
				return
			}
			reply(w, id)
		}
	})
	m.HandleFunc("POST /api/receive", func(w http.ResponseWriter, r *http.Request) {
		if req, ok := body[receiveRequest](w, r); ok {
			id, err := a.startJob("receive", func(j *job) error { return a.receive(j, req) })
			if err != nil {
				fail(w, err)
				return
			}
			reply(w, id)
		}
	})
	m.HandleFunc("POST /api/verify", func(w http.ResponseWriter, r *http.Request) {
		req, ok := body[struct {
			Set string `json:"set"`
		}](w, r)
		if !ok {
			return
		}
		id, err := a.startJob("verify", func(j *job) error { return a.verify(j, req.Set) })
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, id)
	})
	m.HandleFunc("POST /api/job/{action}", a.postJob)
	m.HandleFunc("POST /api/package/delete", a.deletePackage)
	m.HandleFunc("POST /api/launcher/restart", func(w http.ResponseWriter, r *http.Request) {
		in := epic.Find()
		go func() {
			epic.Close(in)
			for i := 0; i < 60 && epic.Running(); i++ {
				if i == 14 {
					epic.Kill(in)
				}
				time.Sleep(300 * time.Millisecond)
			}
			_ = epic.Start(in)
		}()
		reply(w, true)
	})
	return a.guard(m)
}

type libraryView struct {
	Path     string `json:"path"`
	Free     int64  `json:"free"`
	Total    int64  `json:"total"`
	Writable bool   `json:"writable"`
}

func (a *App) getState(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("fresh") == "1" {
		a.sizes.forget()
		a.art.retry()
	}
	e := a.epic()
	views := []libraryView{}
	for _, p := range e.Folders {
		ok := epic.Writable(p)
		f, t := space(p)
		views = append(views, libraryView{p, f, t, ok})
	}
	measuring := a.sizes.fill(e.Games, 900*time.Millisecond)
	reply(w, map[string]any{
		"version": a.Version, "launcher": e.Install.Kind, "libraries": views, "games": e.Games, "measuring": measuring,
		"settings": a.config(),
	})
}

type partView struct {
	N     int    `json:"n"`
	Drive string `json:"drive"`
	Label string `json:"label"`
	Size  int64  `json:"size"`
}

type packageView struct {
	pack.Info
	Parts    []partView `json:"parts"`
	Missing  []int      `json:"missing"` // part numbers that are not plugged in
	Complete bool       `json:"complete"`
	Stored   int64      `json:"stored"`
	start    map[int64]pack.Part
}

// packages merges what the connected drives hold into one entry per package.
func packages(ds []drives.Drive) []*packageView {
	out := []*packageView{}
	var rs []string
	label := map[string]string{}
	for _, d := range ds {
		rs = append(rs, d.Path)
		label[d.Path] = d.Label
	}
	for _, f := range pack.Scan(rs) {
		i := slices.IndexFunc(out, func(p *packageView) bool { return p.Set == f.Set })
		if i < 0 {
			out = append(out, &packageView{Info: f.Info, Parts: []partView{}, Missing: []int{}, start: map[int64]pack.Part{}})
			i = len(out) - 1
		}
		for _, p := range f.Parts {
			if _, dup := out[i].start[p.Start]; dup {
				continue
			}
			out[i].start[p.Start] = p
			out[i].Stored += p.Stored
			out[i].Parts = append(out[i].Parts, partView{N: p.Part, Drive: f.Drive, Label: label[f.Drive], Size: p.Stored})
		}
	}
	for _, p := range out {
		slices.SortFunc(p.Parts, func(a, b partView) int { return a.N - b.N })
		pos, n := int64(0), 0
		for {
			q, ok := p.start[pos]
			if !ok {
				break
			}
			n++
			pos = q.End
		}
		p.Complete = pos == p.Size && n > 0
		if !p.Complete {
			// A gap has a known size only when a later part is present.
			have := map[int]bool{}
			top := 0
			last := false
			for _, q := range p.start {
				have[q.Part] = true
				top = max(top, q.Part)
				last = last || q.Last
			}
			if !last {
				top++
			}
			for i := 1; i <= top; i++ {
				if !have[i] {
					p.Missing = append(p.Missing, i)
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b *packageView) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return out
}

func (a *App) getDrives(w http.ResponseWriter, r *http.Request) {
	ds := drives.List()
	if r.URL.Query().Get("all") != "1" {
		ds = slices.DeleteFunc(ds, func(d drives.Drive) bool { return !d.External })
	}
	reply(w, map[string]any{"drives": ds, "packages": packages(ds)})
}

func (a *App) deletePackage(w http.ResponseWriter, r *http.Request) {
	req, ok := body[struct {
		Set string `json:"set"`
	}](w, r)
	if !ok {
		return
	}
	if a.Busy() {
		w.WriteHeader(http.StatusConflict)
		return
	}
	for _, f := range pack.Scan(roots()) {
		if f.Set == req.Set {
			if err := pack.Remove(f.Dir); err != nil {
				fail(w, err)
				return
			}
		}
	}
	reply(w, true)
}

func (a *App) postJob(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	j := a.job
	a.mu.Unlock()
	if j == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	switch r.PathValue("action") {
	case "pause":
		j.pause()
	case "resume":
		j.unpause()
	case "cancel":
		j.cancel()
	case "skip":
		select {
		case j.skip <- struct{}{}:
		default:
		}
	case "force":
		select {
		case j.force <- struct{}{}:
		default:
		}
	case "drive":
		req, ok := body[struct {
			Path string `json:"path"`
		}](w, r)
		if !ok {
			return
		}
		select {
		case j.pick <- req.Path:
		case <-time.After(2 * time.Second):
		}
	case "free":
		if err := j.freeUsed(); err != nil {
			fail(w, err)
			return
		}
	case "dismiss":
		if s := j.snapshot(); !s.active() {
			a.mu.Lock()
			if a.job == j {
				a.job = nil
			}
			a.mu.Unlock()
			a.poke()
		}
	default:
		http.NotFound(w, r)
		return
	}
	reply(w, true)
}

// getEvents streams job snapshots (server-sent events).
func (a *App) getEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "no streaming", http.StatusInternalServerError)
		return
	}
	ch := make(chan struct{}, 1)
	a.mu.Lock()
	a.wake[ch] = true
	a.mu.Unlock()
	a.watchers.Add(1)
	defer func() {
		a.mu.Lock()
		delete(a.wake, ch)
		a.mu.Unlock()
		a.watchers.Add(-1)
		a.seen.Store(time.Now().Unix())
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	send := func() bool {
		a.mu.Lock()
		j := a.job
		a.mu.Unlock()
		b := []byte("null")
		if j != nil {
			b, _ = json.Marshal(j.snapshot())
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	beat := time.NewTicker(5 * time.Second)
	defer beat.Stop()
	for send() {
		select {
		case <-ch:
			time.Sleep(60 * time.Millisecond) // join bursts of changes into one update
			select {
			case <-ch:
			default:
			}
		case <-beat.C:
		case <-r.Context().Done():
			return
		}
	}
}

func serveImage(w http.ResponseWriter, r *http.Request, p string) {
	b, err := os.ReadFile(p)
	if p == "" || err != nil || !strings.HasPrefix(http.DetectContentType(b), "image/") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

func (a *App) getCover(w http.ResponseWriter, r *http.Request) {
	kind := tall
	if strings.HasPrefix(r.URL.Path, "/api/hero/") {
		kind = wide
	}
	for _, g := range a.epic().Games {
		if g.ID == r.PathValue("appid") {
			serveImage(w, r, a.artwork(g, kind))
			return
		}
	}
	http.NotFound(w, r)
}

func (a *App) getPackageCover(w http.ResponseWriter, r *http.Request) {
	for _, f := range pack.Scan(roots()) {
		if f.Set == r.PathValue("set") {
			name := "cover.jpg"
			if strings.HasPrefix(r.URL.Path, "/api/package-hero/") {
				name = "hero.jpg"
			}
			serveImage(w, r, filepath.Join(f.Dir, name))
			return
		}
	}
	http.NotFound(w, r)
}
