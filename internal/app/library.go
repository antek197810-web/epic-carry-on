package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"epiccarryon/internal/drives"
	"epiccarryon/internal/epic"
)

// space returns the room on the volume of a folder that may not exist yet.
func space(p string) (free, total int64) {
	for {
		if _, err := os.Stat(p); err == nil {
			return drives.Space(p)
		}
		up := filepath.Dir(p)
		if up == p {
			return 0, 0
		}
		p = up
	}
}

// sizes remembers how big games are. The launcher doesn't say, so their folders are added up in
// the background, and only again when a game changes.
type sizes struct {
	mu      sync.Mutex
	known   map[string]int64
	running map[string]chan struct{}
}

func sizeKey(g epic.Game) string { return g.Dir + "|" + g.Version }

func (s *sizes) forget() {
	s.mu.Lock()
	s.known = nil
	s.mu.Unlock()
}

// fill writes known sizes into games, waiting a moment for missing ones. It reports whether some
// are still being measured.
func (s *sizes) fill(games []epic.Game, wait time.Duration) (measuring bool) {
	limit := time.After(wait)
	for i := range games {
		done := s.start(games[i])
		select {
		case <-done:
		case <-limit:
			limit = closed
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range games {
		if n, ok := s.known[sizeKey(games[i])]; ok {
			games[i].Size = n
		} else {
			measuring = true
		}
	}
	return measuring
}

var closed = func() <-chan time.Time { c := make(chan time.Time); close(c); return c }()

var measureSlots = make(chan struct{}, 2)

func (s *sizes) start(g epic.Game) <-chan struct{} {
	k := sizeKey(g)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.known[k]; ok {
		c := make(chan struct{})
		close(c)
		return c
	}
	if c, ok := s.running[k]; ok {
		return c
	}
	if s.running == nil {
		s.running = map[string]chan struct{}{}
	}
	c := make(chan struct{})
	s.running[k] = c
	go func() {
		measureSlots <- struct{}{}
		n := epic.Measure(g.Dir)
		<-measureSlots
		s.mu.Lock()
		if s.known == nil {
			s.known = map[string]int64{}
		}
		s.known[k] = n
		delete(s.running, k)
		s.mu.Unlock()
		close(c)
	}()
	return c
}

func (a *App) sizeOf(g epic.Game) int64 {
	a.sizes.mu.Lock()
	defer a.sizes.mu.Unlock()
	if n, ok := a.sizes.known[sizeKey(g)]; ok {
		return n
	}
	return -1
}

// artwork -------------------------------------------------------------------

const (
	tall = "tall"
	wide = "wide"
)

// artCache keeps cover art. The launcher's catalog only has addresses of the pictures on Epic's
// servers; fetching them is the only thing this program uses the network for.
type artCache struct {
	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	failed map[string]bool
}

func (c *artCache) retry() {
	c.mu.Lock()
	c.failed = nil
	c.mu.Unlock()
}

// artwork returns the file with a game's picture, or "".
func (a *App) artwork(g epic.Game, kind string) string {
	src, fit := g.Tall, "h=640&resize=1&w=480"
	if kind == wide {
		src, fit = g.Wide, "h=480&resize=1&w=854"
	}
	if src == "" || filepath.IsAbs(src) {
		return src
	}
	sum := sha256.Sum256([]byte(kind + src))
	file := filepath.Join(cacheDir("art"), hex.EncodeToString(sum[:12]))
	c := &a.art
	c.mu.Lock()
	if c.locks == nil {
		c.locks = map[string]*sync.Mutex{}
	}
	l := c.locks[file]
	if l == nil {
		l = &sync.Mutex{}
		c.locks[file] = l
	}
	c.mu.Unlock()
	l.Lock()
	defer l.Unlock()
	if _, err := os.Stat(file); err == nil {
		return file
	}
	c.mu.Lock()
	bad := c.failed[file]
	c.mu.Unlock()
	if bad {
		return ""
	}
	u, err := url.Parse(src)
	if err == nil {
		small := *u
		small.RawQuery = fit // Epic's image server makes a smaller copy
		if err = fetch(small.String(), file); err != nil {
			err = fetch(u.String(), file)
		}
	}
	if err != nil {
		c.mu.Lock()
		if c.failed == nil {
			c.failed = map[string]bool{}
		}
		c.failed[file] = true
		c.mu.Unlock()
		return ""
	}
	return file
}

func epicHost(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	for _, d := range []string{"epicgames.com", "unrealengine.com", "epicgamescdn.com"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return u.Scheme == "https"
		}
	}
	return false
}

var pictures = &http.Client{
	Timeout: 12 * time.Second,
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !epicHost(r.URL) {
			return errors.New("redirect refused")
		}
		return nil
	},
}

func fetch(address, file string) error {
	u, err := url.Parse(address)
	if err != nil || !epicHost(u) {
		return errors.New("not an Epic address")
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "image/jpeg,image/png,image/webp")
	r, err := pictures.Do(req)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
	if err != nil {
		return err
	}
	if r.StatusCode != http.StatusOK || !strings.HasPrefix(http.DetectContentType(b), "image/") {
		return errors.New("no picture")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(file+".tmp", file)
}
