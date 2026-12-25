package pack

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"epiccarryon/internal/epic"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const (
	gameID = "11AA22BB33CC44DD55EE66FF77AA88BB"
	dlcID  = "22AA22BB33CC44DD55EE66FF77AA88BB"
)

func nothing() error { return nil }

// launcher is a data folder of the new Epic Games Launcher.
func launcher(root string) epic.Install {
	return epic.Install{Kind: epic.V2, Data: filepath.Join(root, "launcher")}
}

func fakeGame(t *testing.T, root string) epic.Game {
	dir := filepath.Join(root, "Test Game")
	rnd := rand.New(rand.NewSource(1))
	put := func(rel string, n int, compressible bool) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		b := make([]byte, n)
		if compressible {
			for i := range b {
				b[i] = byte(i / 1000)
			}
		} else {
			rnd.Read(b)
		}
		must(t, os.WriteFile(p, b, 0o644))
	}
	put("game.exe", 1_300_000, false)
	put("empty.txt", 0, false)
	put("data/huge.pak", 60_000_000, false) // spans volumes and drives
	put("data/text.bin", 25_000_000, true)
	put("exact.bin", BlockSize, false)
	for i := 0; i < 400; i++ {
		put(fmt.Sprintf("data/small/żółć %03d.txt", i), rnd.Intn(9000), i%2 == 0)
	}
	put("zz/last-empty", 0, false)
	must(t, os.MkdirAll(filepath.Join(dir, "emptydir", "inner"), 0o755))
	put(".egstore/"+gameID+".manifest", 90_000, false)
	put(".egstore/"+gameID+".mancpn", 200, true)
	put(".egstore/"+dlcID+".manifest", 9_000, false)
	line := `{"installationId":%q,%s"complete":true,"dir":%q,"platform":"Windows","namespace":"ns","itemId":%q,"artifactId":%q,"version":"1.0","tags":[""],"sidecar":{"revision":3},"launchCommand":"-x","launchExecutable":"game.exe","writtenAt":"2026-12-10T16:53:58Z"}` + "\n"
	log := `{"version":1,"writtenAt":"2026-12-10T16:55:52Z","entries":2}` + "\n" +
		fmt.Sprintf(line, gameID, "", dir, "item", "app10") +
		fmt.Sprintf(line, dlcID, fmt.Sprintf(`"parentInstallationId":%q,`, gameID), dir, "dlcitem", "dlc11")
	in := launcher(root)
	must(t, os.MkdirAll(in.Data, 0o755))
	must(t, os.WriteFile(filepath.Join(in.Data, "installations.jsonl"), []byte(log), 0o644))
	gs := in.Games()
	if len(gs) != 1 || len(gs[0].Records) != 2 {
		t.Fatalf("found %+v", gs)
	}
	return gs[0]
}

func same(t *testing.T, a, b string) {
	t.Helper()
	count := func(root string) (m map[string][]byte) {
		m = map[string][]byte{}
		must(t, filepath.Walk(root, func(p string, i os.FileInfo, err error) error {
			must(t, err)
			rel, _ := filepath.Rel(root, p)
			if i.IsDir() {
				m[rel+"/"] = nil
				return nil
			}
			d, err := os.ReadFile(p)
			must(t, err)
			m[rel] = append(d, []byte(i.ModTime().Truncate(1e9).String())...)
			return nil
		}))
		return
	}
	x, y := count(a), count(b)
	if len(x) != len(y) {
		t.Fatalf("%d vs %d entries", len(x), len(y))
	}
	for k, v := range x {
		if w, ok := y[k]; !ok || !bytes.Equal(v, w) {
			t.Fatalf("%s differs", k)
		}
	}
}

// export copies to drives that pretend to have the given free space.
func export(t *testing.T, g epic.Game, compress bool, rooms ...int64) ([]string, *Index, []Part) {
	t.Helper()
	ix, root, err := BuildIndex(context.Background(), g, nil)
	must(t, err)
	var ds []string
	free := map[string]int64{}
	for _, r := range rooms {
		d := t.TempDir()
		ds = append(ds, d)
		free[d] = r
	}
	i := 0
	var parts []Part
	var moved int64
	files := 0
	_, err = Export(context.Background(), ix, root, ExportOptions{
		Compress: compress, Reserve: 1, MinPart: 1 << 20, VolumeSize: 20 << 20,
		Free: func(d string) int64 { return free[d] },
	}, Hooks{
		NextDrive: func(context.Context, int, int64) (string, error) {
			if i == len(ds) {
				return "", ErrNoRoom
			}
			i++
			return ds[i-1], nil
		},
		Moved:    func(r, _ int64) { moved += r },
		Files:    func(_ []string, n int) { files += n },
		PartDone: func(p Part, _ string) { parts = append(parts, p) },
	})
	must(t, err)
	if moved != ix.Size || files != ix.FileCount {
		t.Fatalf("progress says %d/%d bytes, %d/%d files", moved, ix.Size, files, ix.FileCount)
	}
	return ds, ix, parts
}

func next(ds []string) func(context.Context, int, int64) (string, Part, error) {
	return func(_ context.Context, _ int, pos int64) (string, Part, error) {
		for _, f := range Scan(ds) {
			for _, p := range f.Parts {
				if p.Start == pos {
					return f.Dir, p, nil
				}
			}
		}
		return "", Part{}, ErrNoRoom
	}
}

func TestRoundTripAcrossDrives(t *testing.T) {
	for _, compress := range []bool{false, true} {
		a, b := t.TempDir(), t.TempDir()
		g := fakeGame(t, a)
		ds, _, parts := export(t, g, compress, 30<<20, 500_000 /* too small, skipped */, 25<<20, 200<<20)
		if len(parts) != 3 || !parts[2].Last {
			t.Fatalf("parts: %+v", parts)
		}
		found := Scan(ds)
		if len(found) != 3 {
			t.Fatalf("scan found %d", len(found))
		}
		ix, err := LoadIndex(found[2].Dir)
		must(t, err)
		st, err := Unpack(context.Background(), ix, filepath.Join(b, "Test Game"), Hooks{NextPart: next(ds)})
		must(t, err)
		in := launcher(b)
		if _, err := os.Stat(st.Game); err == nil || len(in.Games()) != 0 {
			t.Fatal("visible before commit")
		}
		kept, err := st.Commit(func() error { return in.Register(ix.Records, st.Game, "") })
		must(t, err)
		if kept != "" {
			t.Fatal("backup without a reason")
		}
		same(t, g.Dir, filepath.Join(b, "Test Game"))
		es, _ := os.ReadDir(b)
		if len(es) != 2 { // the game and the launcher's data
			t.Fatal("staging left behind", es)
		}
		if gs := in.Games(); len(gs) != 1 || !gs[0].Complete || gs[0].ID != "app10" || len(gs[0].Records) != 2 || gs[0].Dir != st.Game {
			t.Fatalf("%+v", gs)
		}
	}
}

func TestMergeKeepsExtraFiles(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	g := fakeGame(t, a)
	ds, _, _ := export(t, g, true, 500<<20)
	old := filepath.Join(b, "Test Game")
	must(t, os.MkdirAll(old, 0o755))
	must(t, os.WriteFile(filepath.Join(old, "mod.txt"), []byte("mine"), 0o644))
	must(t, os.WriteFile(filepath.Join(old, "game.exe"), []byte("old"), 0o444))
	ix, err := LoadIndex(Scan(ds)[0].Dir)
	must(t, err)
	st, err := Unpack(context.Background(), ix, filepath.Join(b, "Test Game"), Hooks{NextPart: next(ds)})
	must(t, err)
	same1, _ := os.ReadFile(filepath.Join(g.Dir, "exact.bin"))
	must(t, os.WriteFile(filepath.Join(old, "exact.bin"), same1, 0o644))
	kept, err := st.Commit(nothing)
	must(t, err)
	if x, _ := os.ReadFile(filepath.Join(kept, "game.exe")); string(x) != "old" {
		t.Fatal("replaced file not kept")
	}
	if _, err := os.Stat(filepath.Join(kept, "exact.bin")); err == nil {
		t.Fatal("identical file kept for nothing")
	}
	if x, _ := os.ReadFile(filepath.Join(old, "mod.txt")); string(x) != "mine" {
		t.Fatal("mod lost")
	}
	must(t, os.Remove(filepath.Join(old, "mod.txt")))
	x, _ := os.ReadFile(filepath.Join(old, "game.exe"))
	y, _ := os.ReadFile(filepath.Join(g.Dir, "game.exe"))
	if !bytes.Equal(x, y) {
		t.Fatal("game.exe not replaced")
	}
}

func TestCorruptionIsCaughtAndCleanedUp(t *testing.T) {
	for _, at := range []int64{10, 5000, -1} { // header, data, truncated file
		a, b := t.TempDir(), t.TempDir()
		g := fakeGame(t, a)
		ds, ix, _ := export(t, g, false, 500<<20)
		v := filepath.Join(Scan(ds)[0].Dir, volumeName(1, 1))
		if at < 0 {
			must(t, os.Truncate(v, 1234567))
		} else {
			f, err := os.OpenFile(v, os.O_RDWR, 0)
			must(t, err)
			var x [1]byte
			f.ReadAt(x[:], at)
			x[0] ^= 1
			f.WriteAt(x[:], at)
			f.Close()
		}
		_, err := Unpack(context.Background(), ix, filepath.Join(b, "Test Game"), Hooks{NextPart: next(ds)})
		if !errors.Is(err, ErrCorrupt) {
			t.Fatalf("at %d: %v", at, err)
		}
		if es, _ := os.ReadDir(b); len(es) != 0 {
			t.Fatal("left files behind")
		}
	}
}

func TestSourceChange(t *testing.T) {
	g := fakeGame(t, t.TempDir())
	ix, root, err := BuildIndex(context.Background(), g, nil)
	must(t, err)
	must(t, os.Truncate(filepath.Join(g.Dir, "data", "huge.pak"), 100))
	d := t.TempDir()
	_, err = Export(context.Background(), ix, root, ExportOptions{Free: func(string) int64 { return 1 << 40 }},
		Hooks{NextDrive: func(context.Context, int, int64) (string, error) { return d, nil }})
	if !errors.Is(err, ErrChanged) {
		t.Fatal(err)
	}
}

func TestCancel(t *testing.T) {
	g := fakeGame(t, t.TempDir())
	ix, root, err := BuildIndex(context.Background(), g, nil)
	must(t, err)
	d := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	dirs, err := Export(ctx, ix, root, ExportOptions{Free: func(string) int64 { return 1 << 40 }},
		Hooks{NextDrive: func(context.Context, int, int64) (string, error) { return d, nil },
			Moved: func(int64, int64) { cancel() }})
	if !errors.Is(err, context.Canceled) || len(dirs) != 1 {
		t.Fatal(err, dirs)
	}
	if fs := Scan([]string{d}); len(fs) != 1 || len(fs[0].Parts) != 0 {
		t.Fatal("unfinished part looks finished")
	}
	must(t, Remove(dirs[0]))
	if es, _ := os.ReadDir(d); len(es) != 0 {
		t.Fatal("not cleaned")
	}
}

func TestHostileIndex(t *testing.T) {
	ok := func() *Index {
		return &Index{Info: Info{Format: 1, Set: "0123456789ab", AppID: "app", InstallDir: "G", Size: 1},
			Records: []epic.Record{{ID: gameID, App: "app", Executable: `bin\game.exe`}}, Files: []File{{Path: "a/b", Size: 1}}}
	}
	must(t, ok().Validate())
	for name, f := range map[string]func(*Index){
		"parent":     func(i *Index) { i.Files[0].Path = "../x" },
		"inner":      func(i *Index) { i.Files[0].Path = "a/../../x" },
		"absolute":   func(i *Index) { i.Files[0].Path = "/etc/x" },
		"drive":      func(i *Index) { i.Files[0].Path = "C:/x" },
		"backslash":  func(i *Index) { i.Files[0].Path = `a\..\..\x` },
		"stream":     func(i *Index) { i.Files[0].Path = "a:b" },
		"device":     func(i *Index) { i.Files[0].Path = "a/NUL" },
		"installdir": func(i *Index) { i.InstallDir = ".." },
		"no record":  func(i *Index) { i.Records = nil },
		"other game": func(i *Index) { i.Records[0].App = "x" },
		"record id":  func(i *Index) { i.Records[0].ID = "../../x" },
		"program":    func(i *Index) { i.Records[0].Executable = `..\..\Windows\x.exe` },
		"program 2":  func(i *Index) { i.Records[0].Executable = `C:\x.exe` },
		"size":       func(i *Index) { i.Size = 5 },
		"negative":   func(i *Index) { i.Files[0].Size = -1 },
		"set":        func(i *Index) { i.Set = "../../../../" },
		"appid":      func(i *Index) { i.AppID = "1/2" },
		"dirs":       func(i *Index) { i.Dirs = []string{"../x"} },
		"version":    func(i *Index) { i.Format = 2 },
	} {
		i := ok()
		f(i)
		if i.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
