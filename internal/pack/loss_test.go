package pack

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The game already exists on the target and one file can't be replaced half-way through.
func TestFailedMergeRestoresOldGame(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	g := fakeGame(t, a)
	ds, ix, _ := export(t, g, true, 500<<20)
	old := filepath.Join(b, "Test Game")
	must(t, os.MkdirAll(filepath.Join(old, "zz", "last-empty", "x"), 0o755)) // a folder where a file should go
	must(t, os.MkdirAll(filepath.Join(old, "data"), 0o755))
	must(t, os.WriteFile(filepath.Join(old, "game.exe"), []byte("old exe"), 0o644))
	must(t, os.WriteFile(filepath.Join(old, "data", "text.bin"), []byte("old data"), 0o644))
	st, err := Unpack(context.Background(), ix, filepath.Join(b, "Test Game"), Hooks{NextPart: next(ds)})
	must(t, err)
	if _, err := st.Commit(nothing); err == nil {
		t.Fatal("expected an error")
	}
	for f, want := range map[string]string{"game.exe": "old exe", "data/text.bin": "old data"} {
		got, _ := os.ReadFile(filepath.Join(old, filepath.FromSlash(f)))
		if !bytes.Equal(got, []byte(want)) {
			t.Errorf("%s was not restored", f)
		}
	}
	if _, err := os.Stat(filepath.Join(old, "exact.bin")); err == nil {
		t.Error("new files left in the old game")
	}
}

// The launcher's list can't be written: the old game comes back and nothing is left behind.
func TestFailedRegisterRestoresOldGame(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	g := fakeGame(t, a)
	ds, ix, _ := export(t, g, true, 500<<20)
	for _, exists := range []bool{true, false} {
		old := filepath.Join(b, "Test Game")
		if exists {
			must(t, os.MkdirAll(old, 0o755))
			must(t, os.WriteFile(filepath.Join(old, "game.exe"), []byte("old exe"), 0o644))
		} else {
			must(t, os.RemoveAll(old))
		}
		st, err := Unpack(context.Background(), ix, old, Hooks{NextPart: next(ds)})
		must(t, err)
		if _, err := st.Commit(func() error { return os.ErrPermission }); err == nil {
			t.Fatal("expected an error")
		}
		st.Discard()
		got, _ := os.ReadFile(filepath.Join(old, "game.exe"))
		if exists != (string(got) == "old exe") {
			t.Errorf("exists=%v: game.exe has %d bytes", exists, len(got))
		}
		if es, _ := os.ReadDir(b); len(es) > 1 {
			t.Error("leftovers", es)
		}
	}
}

// Power goes out after some files were already swapped.
func TestRecoverAfterCrash(t *testing.T) {
	apps := t.TempDir()
	put := func(rel, text string) {
		p := filepath.Join(apps, filepath.FromSlash(rel))
		must(t, os.MkdirAll(filepath.Dir(p), 0o755))
		must(t, os.WriteFile(p, []byte(text), 0o644))
	}
	put("Game/a.txt", "new")
	put("Game/save/slot1", "new")
	put("Game/b.txt", "untouched")
	put(".epiccarryon-10-0123456789ab/old/a.txt", "old")
	put(".epiccarryon-10-0123456789ab/old/save/slot1", "my save")
	put(".epiccarryon-10-0123456789ab/game/c.txt", "new")
	put(".epiccarryon-10-0123456789ab/merge.json", `{"installdir":"Game"}`)
	put(".epiccarryon-20-0123456789ab/game/big.pak", "half an install of a new game")
	put(".epiccarryon-30-0123456789ab/old/save", "backup that could not be moved")
	Recover(apps)
	for rel, want := range map[string]string{"Game/a.txt": "old", "Game/save/slot1": "my save", "Game/b.txt": "untouched",
		".epiccarryon-30-0123456789ab/old/save": "backup that could not be moved"} {
		if got, _ := os.ReadFile(filepath.Join(apps, filepath.FromSlash(rel))); string(got) != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
	if es, _ := os.ReadDir(apps); len(es) != 2 {
		t.Errorf("leftovers: %v", es)
	}
}

func TestLinksAreReported(t *testing.T) {
	g := fakeGame(t, t.TempDir())
	link := filepath.Join(g.Dir, "mods")
	err := os.Symlink(t.TempDir(), link)
	if st, e := os.Lstat(link); err != nil || e != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Skipf("can't create links here: %v %v", err, e)
	}
	ix, _, err := BuildIndex(context.Background(), g, nil)
	must(t, err)
	if len(ix.Skipped) != 1 || ix.Skipped[0] != "mods" {
		t.Fatal(ix.Skipped)
	}
}

// Copying must never touch the original.
func TestSourceIsUntouched(t *testing.T) {
	a := t.TempDir()
	g := fakeGame(t, a)
	list := func() map[string]os.FileInfo {
		m := map[string]os.FileInfo{}
		must(t, filepath.Walk(g.Dir, func(p string, i os.FileInfo, err error) error { m[p] = i; return err }))
		return m
	}
	before := list()
	export(t, g, true, 500<<20)
	after := list()
	if len(before) != len(after) {
		t.Fatal("file count changed")
	}
	for p, i := range before {
		if j := after[p]; j == nil || j.Size() != i.Size() || !j.ModTime().Equal(i.ModTime()) {
			t.Fatalf("%s changed", p)
		}
	}
	if len(launcher(a).Games()) != 1 {
		t.Fatal("game gone")
	}
}
