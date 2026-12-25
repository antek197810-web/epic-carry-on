// Package epic reads (and extends) what the Epic Games Launcher knows about installed games.
//
// There are two launchers. The one released as a preview in October 2026 ("v2") keeps installs in
//
//	%LOCALAPPDATA%\com.epicgames.eglv2\installations.jsonl
//
// a header line followed by one full record per change; the last record of an installationId is its
// state, and {"deleted":true} removes it. The launcher replays the file when it starts. The older
// launcher ("v1") has one JSON file per install in
//
//	%PROGRAMDATA%\Epic\EpicGamesLauncher\Data\Manifests\*.item
//
// Both need the build manifest in <game>\.egstore\<installationId>.manifest, which travels with the
// game's files. Epic documents none of this; the formats are known from other open-source launchers
// (Legendary, Heroic, Scarlett). Everything is therefore read leniently and backed up before a write.
package epic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	V1 = "v1"
	V2 = "v2"
)

// Install describes the launcher on this computer. Kind is "" when there is none.
type Install struct {
	Kind string
	Data string // v2: ...\com.epicgames.eglv2, v1: ...\EpicGamesLauncher\Data
	Exe  string
}

// Record is one install in a launcher-neutral form. It is what travels in a package.
type Record struct {
	ID         string          `json:"installationId"`
	Parent     string          `json:"parentInstallationId,omitempty"` // set on add-ons
	Dir        string          `json:"-"`
	Namespace  string          `json:"namespace"`
	ItemID     string          `json:"itemId"`
	App        string          `json:"artifactId"`
	Version    string          `json:"version"`
	Tags       []string        `json:"tags"`
	Command    string          `json:"launchCommand"`
	Executable string          `json:"launchExecutable"`
	Sidecar    json.RawMessage `json:"sidecar,omitempty"`
	Title      string          `json:"title,omitempty"`
	Size       int64           `json:"size,omitempty"`
	Item       json.RawMessage `json:"item,omitempty"` // the original .item of the old launcher
	Line       json.RawMessage `json:"line,omitempty"` // the original record of the new launcher

	complete bool
	platform string
	notGame  bool
}

// Game is an installed base game with its add-ons.
type Game struct {
	ID       string   `json:"appid"`
	Name     string   `json:"name"`
	Dir      string   `json:"dir"`
	Version  string   `json:"version"`
	Size     int64    `json:"size"` // -1 while it is being measured
	Complete bool     `json:"complete"`
	Records  []Record `json:"-"`
	Tall     string   `json:"-"` // artwork: an address, or a file on this computer
	Wide     string   `json:"-"`
}

func (g Game) InstallDir() string { return filepath.Base(g.Dir) }

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func (in Install) log() string   { return filepath.Join(in.Data, "installations.jsonl") }
func (in Install) items() string { return filepath.Join(in.Data, "Manifests") }

// records returns the installs the launcher lists right now.
func (in Install) records() []Record {
	switch in.Kind {
	case V2:
		return in.replay()
	case V1:
		return readItems(in.items())
	}
	return nil
}

// lenient decodes JSON and forgives fields whose type isn't the expected one.
func lenient(b []byte, v any) bool {
	err := json.Unmarshal(b, v)
	var t *json.UnmarshalTypeError
	return err == nil || errors.As(err, &t)
}

type v2line struct {
	Record
	Dir      string `json:"dir"`
	Complete bool   `json:"complete"`
	Platform string `json:"platform"`
	Deleted  bool   `json:"deleted"`
}

// readLog returns the install log. The launcher now and then rewrites the file and keeps the
// previous copy, which stands in if the rewrite was cut short.
func (in Install) readLog() ([]byte, error) {
	b, err := os.ReadFile(in.log())
	if errors.Is(err, os.ErrNotExist) {
		if p, e := os.ReadFile(in.log() + ".prev"); e == nil {
			return p, nil
		}
	}
	return b, err
}

func (in Install) replay() []Record {
	b, err := in.readLog()
	if err != nil {
		return nil
	}
	live := map[string]Record{}
	var order []string
	for _, line := range bytes.Split(b, []byte("\n")) {
		var l v2line
		if !lenient(line, &l) || l.ID == "" { // header, blank or torn line
			continue
		}
		if l.Deleted {
			delete(live, l.ID)
			continue
		}
		r := l.Record
		r.Dir, r.complete, r.platform = l.Dir, l.Complete, l.Platform
		r.Title, r.Item, r.Size = "", nil, 0 // these are ours, not the launcher's
		r.Line = bytes.Clone(bytes.TrimSpace(line))
		if _, ok := live[r.ID]; !ok {
			order = append(order, r.ID)
		}
		live[r.ID] = r
	}
	var out []Record
	seen := map[string]bool{}
	for _, id := range order {
		if r, ok := live[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, r)
		}
	}
	return out
}

type itemFile struct {
	InstallationGuid     string
	InstallLocation      string
	InstallSize          int64
	InstallTags          []string
	DisplayName          string
	AppName              string
	AppVersionString     string
	CatalogNamespace     string
	CatalogItemId        string
	LaunchCommand        string
	LaunchExecutable     string
	MainGameAppName      string
	AppCategories        []string
	BIsIncompleteInstall bool `json:"bIsIncompleteInstall"`
}

func (i itemFile) notGame() bool {
	if len(i.AppCategories) == 0 {
		return false
	}
	for _, c := range i.AppCategories {
		if c == "games" {
			return false
		}
	}
	return true
}

func readItem(path string) (itemFile, []byte, error) {
	var i itemFile
	b, err := os.ReadFile(path)
	if err != nil {
		return i, nil, err
	}
	b = []byte(strings.TrimPrefix(string(b), "\ufeff"))
	if !lenient(b, &i) {
		return i, nil, errors.New("not JSON")
	}
	return i, b, nil
}

func readItems(dir string) []Record {
	var out []Record
	byApp := map[string]string{}
	parent := map[int]string{}
	names, _ := filepath.Glob(filepath.Join(dir, "*.item"))
	sort.Strings(names)
	for _, n := range names {
		i, raw, err := readItem(n)
		if err != nil || i.InstallationGuid == "" {
			continue
		}
		out = append(out, Record{
			ID: i.InstallationGuid, Dir: i.InstallLocation, Namespace: i.CatalogNamespace, ItemID: i.CatalogItemId,
			App: i.AppName, Version: i.AppVersionString, Tags: i.InstallTags, Command: i.LaunchCommand,
			Executable: i.LaunchExecutable, Title: i.DisplayName, Size: i.InstallSize, Item: raw,
			complete: !i.BIsIncompleteInstall, platform: "Windows", notGame: i.notGame(),
		})
		byApp[i.AppName] = i.InstallationGuid
		if i.MainGameAppName != "" && i.MainGameAppName != i.AppName {
			parent[len(out)-1] = i.MainGameAppName
		}
	}
	for k, app := range parent {
		out[k].Parent = byApp[app]
		if out[k].Parent == "" {
			out[k].Parent = "?" // add-on of a game that isn't installed
		}
	}
	return out
}

// catalog -------------------------------------------------------------------

type catalogItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	KeyImages []struct {
		Type  string `json:"type"`
		URL   string `json:"url"`
		Local string `json:"localUrl"`
	} `json:"keyImages"`
	Categories []struct {
		Path string `json:"path"`
	} `json:"categories"`
	Main json.RawMessage `json:"mainGameItem"`
}

func (c catalogItem) addOn() bool { return len(c.Main) > 0 && c.Main[0] == '{' }

func (c catalogItem) notGame() bool {
	if len(c.Categories) == 0 {
		return false
	}
	for _, x := range c.Categories {
		if x.Path == "games" {
			return false
		}
	}
	return true
}

func (c catalogItem) image(types ...string) string {
	for _, t := range types {
		for _, k := range c.KeyImages {
			if k.Type != t {
				continue
			}
			if filepath.IsAbs(k.Local) && isFile(k.Local) {
				return k.Local
			}
			if strings.HasPrefix(k.URL, "https://") {
				return k.URL
			}
		}
	}
	return ""
}

func (in Install) catalog() map[string]catalogItem {
	out := map[string]catalogItem{}
	switch in.Kind {
	case V2:
		cache := filepath.Join(in.Data, "cache", "prod")
		if b, err := os.ReadFile(filepath.Join(cache, "catalog-cache.json")); err == nil {
			var c struct {
				Items map[string]struct {
					Item catalogItem `json:"item"`
				} `json:"items"`
			}
			if lenient(b, &c) {
				for id, e := range c.Items {
					out[id] = e.Item
				}
			}
		}
		files, _ := filepath.Glob(filepath.Join(cache, "account", "*", "library-cache.json"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			var l struct {
				Items []struct {
					Title string `json:"title"`
					AppID struct {
						ItemID string `json:"itemId"`
					} `json:"appId"`
				} `json:"items"`
			}
			if !lenient(b, &l) {
				continue
			}
			for _, i := range l.Items {
				if c := out[i.AppID.ItemID]; c.Title == "" && i.AppID.ItemID != "" {
					c.Title = i.Title
					out[i.AppID.ItemID] = c
				}
			}
		}
	case V1:
		b, err := os.ReadFile(filepath.Join(in.Data, "Catalog", "catcache.bin"))
		if err != nil {
			break
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil {
			break
		}
		var items []catalogItem
		if lenient(raw, &items) {
			for _, i := range items {
				out[i.ID] = i
			}
		}
	}
	return out
}

// Games lists installed games, sorted by name.
func (in Install) Games() []Game {
	recs := in.records()
	cat := in.catalog()
	out := []Game{}
	for _, r := range recs {
		if r.Parent != "" || !ValidApp(r.App) || r.Dir == "" || !ValidID(r.ID) || (r.platform != "" && r.platform != "Windows") {
			continue
		}
		dir := filepath.Clean(r.Dir)
		if !ValidDirName(filepath.Base(dir)) || !isDir(dir) {
			continue
		}
		if in.Kind == V2 { // name kept from the old launcher when it was migrated
			if i, _, err := readItem(filepath.Join(in.Data, "import-scan", "v1-items", r.ID+".item")); err == nil {
				r.Title, r.Size = i.DisplayName, i.InstallSize
				r.notGame = i.notGame()
			}
		}
		c := cat[r.ItemID]
		if r.notGame || c.notGame() || c.addOn() { // Unreal Engine, plug-ins, add-ons
			continue
		}
		if r.Title == "" {
			r.Title = c.Title
		}
		if r.Title == "" {
			r.Title = filepath.Base(dir)
		}
		g := Game{ID: r.App, Name: strings.TrimSpace(r.Title), Dir: dir, Version: r.Version, Size: -1, Complete: r.complete,
			Tall: c.image("DieselGameBoxTall", "OfferImageTall", "DieselGameBox"), Wide: c.image("DieselGameBox", "OfferImageWide", "DieselGameBoxTall")}
		g.Records = []Record{r}
		for _, d := range recs {
			if d.Parent == r.ID && d.complete && ValidApp(d.App) && ValidID(d.ID) && SamePath(d.Dir, dir) {
				if d.Title == "" {
					d.Title = cat[d.ItemID].Title
				}
				g.Records = append(g.Records, d)
			}
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// SamePath compares folders the way Windows does.
func SamePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// Downloading reports whether an install or update is unfinished, so the launcher may be busy.
func (in Install) Downloading() bool {
	for _, r := range in.records() {
		if !r.complete && isDir(r.Dir) {
			return true
		}
	}
	return false
}

// Listed reports whether the launcher's list still has all games that were registered in dir. The
// new launcher strikes out records it doesn't accept.
func (in Install) Listed(app, dir string) bool {
	for _, r := range in.records() {
		if r.App == app && SamePath(r.Dir, dir) {
			return true
		}
	}
	return false
}

// Measure adds up the size of a game's folder.
func Measure(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, err := d.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

// validation ----------------------------------------------------------------

var (
	reID  = regexp.MustCompile(`^[0-9A-Fa-f]{32}$`)
	reApp = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.+-]{0,95}$`)
	reRef = regexp.MustCompile(`^[A-Za-z0-9_.-]{0,96}$`)
)

// ValidID reports whether s is an installation id (it becomes part of file names).
func ValidID(s string) bool { return reID.MatchString(s) }

// ValidApp reports whether s looks like Epic's internal name of a game.
func ValidApp(s string) bool { return reApp.MatchString(s) && ValidDirName(s) }

// ValidDirName reports whether s is safe to use as a single folder name on Windows.
func ValidDirName(s string) bool {
	if s == "" || len(s) > 240 || s == "." || s == ".." || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
		return false
	}
	for _, r := range s {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return false
		}
	}
	return !reservedName(s)
}

func reservedName(s string) bool {
	base := strings.ToUpper(s)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		return base[3] >= '1' && base[3] <= '9'
	}
	return false
}

func safeExe(p string) bool {
	if p == "" {
		return true
	}
	for _, seg := range strings.Split(strings.ReplaceAll(p, `\`, "/"), "/") {
		if seg != "." && !ValidDirName(seg) {
			return false
		}
	}
	return true
}

// ValidRecords checks records that came from a removable drive.
func ValidRecords(rs []Record) bool {
	if len(rs) == 0 || len(rs) > 500 || rs[0].Parent != "" {
		return false
	}
	for i, r := range rs {
		if !ValidID(r.ID) || !ValidApp(r.App) || !reRef.MatchString(r.Namespace) || !reRef.MatchString(r.ItemID) ||
			!safeExe(r.Executable) || len(r.Version) > 300 || len(r.Command) > 4000 || len(r.Tags) > 1000 || len(r.Line) > 1<<18 || len(r.Item) > 1<<20 || len(r.Title) > 1000 ||
			(i > 0 && r.Parent != rs[0].ID) {
			return false
		}
	}
	return true
}

// registering ---------------------------------------------------------------

// ErrNoManifest means the game's files arrived without Epic's build manifest, so the launcher
// would ignore a record. The files are fine; the user has to press Install once.
var ErrNoManifest = errors.New("no_manifest")

// ErrNoLauncher means there is no launcher to register with.
var ErrNoLauncher = errors.New("no_launcher")

// Register makes the launcher list a game that already lies in dir. The launcher should be closed.
// backup is a folder for a copy of what gets changed.
func (in Install) Register(recs []Record, dir, backup string) (err error) {
	if in.Kind == "" {
		return ErrNoLauncher
	}
	store := filepath.Join(dir, ".egstore")
	if !isFile(filepath.Join(store, recs[0].ID+".manifest")) {
		return ErrNoManifest
	}
	// A game that was installed here before keeps its own id.
	known := map[string]string{}
	for _, r := range in.records() {
		if SamePath(r.Dir, dir) {
			known[r.App] = r.ID
		}
	}
	var undo []func()
	defer func() {
		if err != nil {
			for i := len(undo) - 1; i >= 0; i-- {
				undo[i]()
			}
		}
	}()
	ids := map[string]string{}
	for _, r := range recs {
		id := r.ID
		if old := known[r.App]; old != "" && !strings.EqualFold(old, id) && ValidID(old) {
			for _, ext := range []string{".manifest", ".mancpn"} {
				from, to := filepath.Join(store, id+ext), filepath.Join(store, old+ext)
				b, e := os.ReadFile(from)
				if e != nil {
					continue
				}
				was, e := os.ReadFile(to)
				undo = append(undo, func() {
					if e == nil {
						_ = os.WriteFile(to, was, 0o644)
					} else {
						_ = os.Remove(to)
					}
				})
				if err := os.WriteFile(to, b, 0o644); err != nil {
					return err
				}
			}
			id = old
		}
		ids[r.ID] = id
	}
	if in.Kind == V2 {
		return in.appendRecords(recs, ids, dir, backup)
	}
	for _, r := range recs {
		if err := in.writeItem(r, recs[0], ids[r.ID], dir, backup); err != nil {
			return err
		}
	}
	return nil
}

func stamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

// line builds a record the way the launcher writes it. Fields this program doesn't know are taken
// over from the original, except those about an unfinished update.
func (r Record) line(dir, id, parent string) ([]byte, error) {
	type field struct {
		key string
		val any
	}
	fs := []field{{"installationId", id}, {"complete", true}, {"dir", dir}, {"platform", "Windows"},
		{"namespace", r.Namespace}, {"itemId", r.ItemID}, {"artifactId", r.App}, {"version", r.Version}, {"tags", tags(r.Tags)}}
	if parent != "" {
		fs = append(fs, field{"parentInstallationId", parent})
	}
	if len(r.Sidecar) > 0 {
		fs = append(fs, field{"sidecar", r.Sidecar})
	}
	fs = append(fs, field{"launchCommand", r.Command}, field{"launchExecutable", r.Executable}, field{"writtenAt", stamp()})
	known := map[string]bool{"deleted": true, "resumesV1Components": true, "parentInstallationId": true, "sidecar": true}
	for _, f := range fs {
		known[f.key] = true
	}
	more := map[string]json.RawMessage{}
	_ = json.Unmarshal(r.Line, &more)
	var extra []string
	for k := range more {
		if !known[k] && !strings.HasPrefix(k, "pending") {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		fs = append(fs, field{k, more[k]})
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	for i, f := range fs {
		b.WriteByte("{,"[min(i, 1)])
		if err := enc.Encode(f.key); err != nil {
			return nil, err
		}
		b.Truncate(b.Len() - 1) // the encoder ends every value with a line break
		b.WriteByte(':')
		if err := enc.Encode(f.val); err != nil {
			return nil, err
		}
		b.Truncate(b.Len() - 1)
	}
	b.WriteString("}\n")
	return b.Bytes(), nil
}

func (in Install) appendRecords(recs []Record, ids map[string]string, dir, backup string) error {
	if err := os.MkdirAll(in.Data, 0o755); err != nil { // the launcher was never started
		return err
	}
	_, missing := os.Stat(in.log())
	old, err := in.readLog()
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var b bytes.Buffer
	if len(old) == 0 {
		b.WriteString(`{"version":1,"writtenAt":"` + stamp() + `","entries":0}` + "\n")
	} else {
		if err := keep(backup, "installations.jsonl", old); err != nil {
			return err
		}
		if missing != nil {
			b.Write(old)
		}
		if old[len(old)-1] != '\n' {
			b.WriteByte('\n')
		}
	}
	for _, r := range recs {
		parent := ""
		if r.Parent != "" {
			parent = ids[r.Parent]
		}
		line, err := r.line(dir, ids[r.ID], parent)
		if err != nil {
			return err
		}
		b.Write(line)
	}
	f, err := os.OpenFile(in.log(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(b.Bytes()) // one write, so a reader never sees half a record
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		if missing != nil {
			_ = os.Remove(in.log())
		} else {
			_ = os.Truncate(in.log(), int64(len(old)))
		}
	}
	return err
}

func tags(t []string) []string {
	if len(t) == 0 {
		return []string{""}
	}
	return t
}

func keep(dir, name string, b []byte) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, time.Now().Format("20060102-150405 ")+name), b, 0o644)
}

// writeItem registers a game with the old launcher.
func (in Install) writeItem(r, base Record, id, dir, backup string) error {
	m := map[string]any{}
	if len(r.Item) == 0 || json.Unmarshal(r.Item, &m) != nil || len(m) == 0 {
		// The package comes from the new launcher: fill in what the old one expects and let it
		// verify the game once, which completes the rest.
		m = map[string]any{
			"FormatVersion": 0, "bIsApplication": true, "bIsExecutable": true, "bIsManaged": false,
			"bRequiresAuth": true, "bAllowMultipleInstances": false, "bCanRunOffline": true, "bAllowUriCmdArgs": false,
			"BaseURLs": []string{}, "BuildLabel": "Live", "ChunkDbs": []string{}, "CompatibleApps": []string{},
			"AppCategories": []string{"public", "games", "applications"}, "InstallSessionId": "", "InstallComponents": []string{},
			"HostInstallationGuid": "00000000000000000000000000000000", "PrereqIds": []string{}, "PrereqSHA1Hash": "",
			"LastPrereqSucceededSHA1Hash": "", "TechnicalType": "games,applications", "VaultThumbnailUrl": "", "VaultTitleText": "",
			"MainWindowProcessName": "", "ProcessNames": []string{}, "BackgroundProcessNames": []string{}, "OwnershipToken": "false",
			"MandatoryAppFolderName": filepath.Base(dir), "DisplayName": r.Title, "InstallSize": r.Size,
		}
		m["bNeedsValidation"] = true
	}
	at := strings.ReplaceAll(dir, "/", string(filepath.Separator))
	for k, v := range map[string]any{
		"bIsIncompleteInstall": false, "InstallationGuid": id, "InstallLocation": at, "ManifestLocation": at + "/.egstore",
		"StagingLocation": at + "/.egstore/bps", "AppName": r.App, "FullAppName": r.App, "AppVersionString": r.Version,
		"CatalogNamespace": r.Namespace, "CatalogItemId": r.ItemID, "InstallTags": tags(r.Tags),
		"LaunchCommand": r.Command, "LaunchExecutable": r.Executable, "MainGameAppName": base.App,
		"MainGameCatalogNamespace": base.Namespace, "MainGameCatalogItemId": base.ItemID,
	} {
		m[k] = v
	}
	b, err := json.MarshalIndent(m, "", "\t")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(in.items(), 0o755); err != nil {
		return err
	}
	to := filepath.Join(in.items(), id+".item")
	if old, err := os.ReadFile(to); err == nil {
		if err := keep(backup, id+".item", old); err != nil {
			return err
		}
	}
	return os.WriteFile(to, b, 0o644)
}

// Folders returns the places games are installed in: where the current ones are, the launcher's
// default, and one given by the user.
func (in Install) Folders(games []Game, custom string) []string {
	var out []string
	add := func(p string) {
		if p == "" || !filepath.IsAbs(p) {
			return
		}
		p = filepath.Clean(p)
		for _, q := range out {
			if SamePath(p, q) {
				return
			}
		}
		out = append(out, p)
	}
	if isDir(custom) {
		add(custom)
	}
	n := map[string]int{}
	for _, g := range games {
		n[filepath.Dir(g.Dir)]++
	}
	dirs := make([]string, 0, len(n))
	for d := range n {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if n[dirs[i]] != n[dirs[j]] {
			return n[dirs[i]] > n[dirs[j]]
		}
		return dirs[i] < dirs[j]
	})
	if in.Kind != "" {
		add(DefaultFolder(in))
	}
	for _, d := range dirs {
		add(d)
	}
	return out
}

// Writable reports whether games can be put into the folder, creating it when needed.
func Writable(folder string) bool {
	if os.MkdirAll(folder, 0o755) != nil {
		return false
	}
	p, err := os.MkdirTemp(folder, ".epiccarryon-test-")
	if err != nil {
		return false
	}
	return os.Remove(p) == nil
}
