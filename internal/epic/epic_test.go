package epic

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	idA = "11AA22BB33CC44DD55EE66FF77AA88BB"
	idB = "AAAABBBBCCCCDDDDEEEEFFFF00001111"
	idC = "0123456789ABCDEF0123456789ABCDEF"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p, text string) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(text), 0o644))
}

func rec(id, app, item, dir, more string) string {
	d, _ := json.Marshal(dir)
	return fmt.Sprintf(`{"installationId":%q,"complete":true,"dir":%s,"platform":"Windows","namespace":"ns","itemId":%q,"artifactId":%q,"version":"1.0","tags":[""],"sidecar":{"revision":0},"launchCommand":"","launchExecutable":"g.exe"%s,"writtenAt":"2026-12-10T16:53:58Z"}`, id, d, item, app, more)
}

const header = `{"version":1,"writtenAt":"2026-12-10T16:55:52Z","entries":2}`

var rootDir = regexp.MustCompile(`"ROOT/[^"]*"`)

func setup(t *testing.T, lines ...string) (Install, string) {
	root := t.TempDir()
	in := Install{Kind: V2, Data: filepath.Join(root, "eglv2")}
	for i := range lines {
		lines[i] = rootDir.ReplaceAllStringFunc(lines[i], func(m string) string {
			b, _ := json.Marshal(filepath.Join(root, strings.Trim(m, `"`)[len("ROOT/"):]))
			return string(b)
		})
	}
	write(t, in.log(), header+"\n"+strings.Join(lines, "\n"))
	for _, d := range []string{"A", "B", "C"} {
		must(t, os.MkdirAll(filepath.Join(root, d, ".egstore"), 0o755))
	}
	return in, root
}

func TestReplay(t *testing.T) {
	in, root := setup(t,
		rec(idA, "appA", "itemA", "ROOT/A", ""),
		rec(idB, "appB", "itemB", "ROOT/B", ""),
		"", "{torn",
		rec(idC, "dlc", "itemD", "ROOT/A", `,"parentInstallationId":"`+idA+`"`),
		`{"installationId":"`+idB+`","deleted":true,"writtenAt":"x"}`,
		strings.Replace(rec(idA, "appA", "itemA", "ROOT/A", `,"pendingVersion":"2"`), `"complete":true`, `"complete":false`, 1),
		strings.Replace(rec(idA, "appA", "itemA", "ROOT/A", ""), `"1.0"`, `"2.0"`, 1),
	)
	write(t, filepath.Join(in.Data, "cache", "prod", "catalog-cache.json"), `{"items":{"itemA":{"item":{"id":"itemA","title":"Game A","keyImages":[
		{"type":"DieselGameBox","url":"https://cdn1.epicgames.com/w.jpg","localUrl":null},{"type":"DieselGameBoxTall","url":"https://cdn1.epicgames.com/t.jpg","localUrl":7}],
		"categories":[{"path":"games"}],"mainGameItem":null}}},"schemaVersion":1}`)
	gs := in.Games()
	if len(gs) != 1 {
		t.Fatalf("%+v", gs)
	}
	g := gs[0]
	if g.Name != "Game A" || g.Version != "2.0" || !g.Complete || len(g.Records) != 2 || g.Dir != filepath.Join(root, "A") ||
		g.Tall != "https://cdn1.epicgames.com/t.jpg" || g.Wide != "https://cdn1.epicgames.com/w.jpg" {
		t.Fatalf("%+v", g)
	}
	// The launcher was interrupted while rewriting its log.
	must(t, os.Rename(in.log(), in.log()+".prev"))
	if len(in.Games()) != 1 {
		t.Fatal("previous copy ignored")
	}
}

func TestSkipsWhatIsNoGame(t *testing.T) {
	in, _ := setup(t,
		rec(idA, "UE_5.6", "engine", "ROOT/A", ""),
		rec(idB, "addon", "addon", "ROOT/B", ""),
		rec(idC, "gone", "x", "ROOT/nowhere", ""))
	write(t, filepath.Join(in.Data, "cache", "prod", "catalog-cache.json"), `{"items":{
		"engine":{"item":{"title":"Unreal Engine","categories":[{"path":"engines"}]}},
		"addon":{"item":{"title":"DLC","categories":[{"path":"games"}],"mainGameItem":{"id":"q"}}}}}`)
	if gs := in.Games(); len(gs) != 0 {
		t.Fatalf("%+v", gs)
	}
}

func TestTitles(t *testing.T) {
	in, _ := setup(t, rec(idA, "appA", "itemA", "ROOT/A", ""), rec(idB, "appB", "itemB", "ROOT/B", ""), rec(idC, "appC", "itemC", "ROOT/C", ""))
	write(t, filepath.Join(in.Data, "import-scan", "v1-items", idA+".item"), `{"DisplayName":"From Item","AppCategories":["public","games"]}`)
	write(t, filepath.Join(in.Data, "cache", "prod", "account", "z", "library-cache.json"), `{"items":[{"title":"From Library","appId":{"itemId":"itemB"}}]}`)
	var names []string
	for _, g := range in.Games() {
		names = append(names, g.Name)
	}
	if strings.Join(names, ",") != "C,From Item,From Library" {
		t.Fatal(names)
	}
}

func TestRegisterNewLauncher(t *testing.T) {
	src, root := setup(t, rec(idA, "appA", "itemA", "ROOT/A", `,"futureField":{"x":1},"pendingVersion":"9"`),
		rec(idC, "dlc", "itemD", "ROOT/A", `,"parentInstallationId":"`+idA+`"`))
	recs := src.Games()[0].Records

	dst, home := setup(t, rec(idB, "appB", "itemB", "ROOT/B", "")) // no line break at the end
	before, _ := os.ReadFile(dst.log())
	game := filepath.Join(home, "A")
	if err := dst.Register(recs, game, ""); !errors.Is(err, ErrNoManifest) {
		t.Fatal(err)
	}
	write(t, filepath.Join(game, ".egstore", idA+".manifest"), "build")
	backup := t.TempDir()
	must(t, dst.Register(recs, game, backup))
	after, _ := os.ReadFile(dst.log())
	if !strings.HasPrefix(string(after), string(before)+"\n{") || after[len(after)-1] != '\n' {
		t.Fatalf("not appended:\n%s", after)
	}
	if es, _ := os.ReadDir(backup); len(es) != 1 {
		t.Fatal("no backup")
	}
	lines := strings.Split(strings.TrimSpace(string(after)), "\n")
	var m map[string]any
	must(t, json.Unmarshal([]byte(lines[len(lines)-2]), &m))
	if m["dir"] != game || m["complete"] != true || m["pendingVersion"] != nil || m["futureField"] == nil || m["installationId"] != idA {
		t.Fatal(m)
	}
	if !strings.HasPrefix(lines[len(lines)-2], `{"installationId":"`+idA+`","complete":true,"dir":`) {
		t.Fatal(lines[len(lines)-2])
	}
	gs := dst.Games()
	if len(gs) != 2 || len(gs[0].Records) != 2 || strings.Contains(string(after), root) || !dst.Listed("appA", game) {
		t.Fatalf("%+v", gs)
	}
}

// A game that is installed already keeps the id the launcher knows it by.
func TestRegisterOverExisting(t *testing.T) {
	src, _ := setup(t, rec(idA, "appA", "itemA", "ROOT/A", ""))
	recs := src.Games()[0].Records
	dst, home := setup(t, strings.Replace(rec(idB, "appA", "itemA", "ROOT/A", ""), `"1.0"`, `"0.9"`, 1))
	store := filepath.Join(home, "A", ".egstore")
	write(t, filepath.Join(store, idA+".manifest"), "new build")
	write(t, filepath.Join(store, idA+".mancpn"), "{}")
	write(t, filepath.Join(store, idB+".manifest"), "old build")
	must(t, dst.Register(recs, filepath.Join(home, "A"), ""))
	gs := dst.Games()
	if len(gs) != 1 || gs[0].Records[0].ID != idB || gs[0].Version != "1.0" {
		t.Fatalf("%+v", gs)
	}
	if b, _ := os.ReadFile(filepath.Join(store, idB+".manifest")); string(b) != "new build" {
		t.Fatal("manifest not updated")
	}
}

func TestRegisterWithoutAnyLog(t *testing.T) {
	src, _ := setup(t, rec(idA, "appA", "itemA", "ROOT/A", ""))
	home := t.TempDir()
	dst := Install{Kind: V2, Data: filepath.Join(home, "never", "started")}
	write(t, filepath.Join(home, "A", ".egstore", idA+".manifest"), "x")
	must(t, dst.Register(src.Games()[0].Records, filepath.Join(home, "A"), t.TempDir()))
	b, _ := os.ReadFile(dst.log())
	if !strings.HasPrefix(string(b), `{"version":1,"writtenAt":"`) || len(dst.Games()) != 1 {
		t.Fatalf("%s", b)
	}
}

func TestOldLauncher(t *testing.T) {
	root := t.TempDir()
	in := Install{Kind: V1, Data: filepath.Join(root, "Data")}
	dir := filepath.Join(root, "A")
	item := func(id, app, main, title string) {
		b, _ := json.Marshal(map[string]any{"InstallationGuid": id, "AppName": app, "MainGameAppName": main, "DisplayName": title, "InstallLocation": dir,
			"AppVersionString": "1.0", "CatalogNamespace": "ns", "CatalogItemId": "i" + app, "LaunchExecutable": "g.exe", "InstallSize": 5, "AppCategories": []string{"games"}, "Custom": 1})
		write(t, filepath.Join(in.items(), id+".item"), string(b))
	}
	item(idA, "appA", "appA", "Game A")
	item(idC, "dlc", "appA", "Extra")
	write(t, filepath.Join(dir, ".egstore", idA+".manifest"), "x")
	cat, _ := json.Marshal([]any{map[string]any{"id": "iappA", "title": "x", "keyImages": []any{map[string]any{"type": "DieselGameBoxTall", "url": "https://cdn1.epicgames.com/t.jpg"}}, "categories": []any{map[string]any{"path": "games"}}}})
	write(t, filepath.Join(in.Data, "Catalog", "catcache.bin"), base64.StdEncoding.EncodeToString(cat))
	gs := in.Games()
	if len(gs) != 1 || gs[0].Name != "Game A" || len(gs[0].Records) != 2 || gs[0].Tall == "" {
		t.Fatalf("%+v", gs)
	}

	// old -> old, old -> new, new -> old
	home := t.TempDir()
	to := filepath.Join(home, "A")
	write(t, filepath.Join(to, ".egstore", idA+".manifest"), "x")
	v1, v2 := Install{Kind: V1, Data: filepath.Join(home, "v1")}, Install{Kind: V2, Data: filepath.Join(home, "v2")}
	must(t, v1.Register(gs[0].Records, to, ""))
	if g := v1.Games(); len(g) != 1 || g[0].Dir != to || len(g[0].Records) != 2 || !strings.Contains(string(g[0].Records[0].Item), `"Custom": 1`) {
		t.Fatalf("%+v", g)
	}
	must(t, v2.Register(gs[0].Records, to, ""))
	g := v2.Games()
	if len(g) != 1 || len(g[0].Records) != 2 {
		t.Fatalf("%+v", g)
	}
	back := Install{Kind: V1, Data: filepath.Join(home, "back")}
	must(t, back.Register(g[0].Records, to, ""))
	if g := back.Games(); len(g) != 1 || g[0].Dir != to || len(g[0].Records) != 2 {
		t.Fatalf("%+v", g)
	}
}
