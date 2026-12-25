package pack

import (
	"bytes"
	"context"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"epiccarryon/internal/epic"
)

func verify(t *testing.T, ix *Index, local string, ds []string) (*Verdict, int64, int) {
	t.Helper()
	v := NewVerdict(ix)
	var moved int64
	files := 0
	h := Hooks{Moved: func(r, _ int64) { moved += r }, Files: func(_ []string, n int) { files += n }}
	for _, f := range Scan(ds) {
		for _, p := range f.Parts {
			must(t, VerifyPart(context.Background(), ix, local, f.Dir, p, h, v))
		}
	}
	return v, moved, files
}

func counts(v *Verdict) [3]int {
	return [3]int{len(v.Files(Damaged)), len(v.Files(Changed)), len(v.Files(Missing))}
}

func TestVerify(t *testing.T) {
	setup := func() (epic.Game, *Index, []string) {
		g := fakeGame(t, t.TempDir())
		ds, ix, parts := export(t, g, true, 30<<20, 200<<20)
		if len(parts) != 2 {
			t.Fatalf("%d parts", len(parts))
		}
		return g, ix, ds
	}

	g, ix, ds := setup()
	v, moved, files := verify(t, ix, g.Dir, ds)
	if counts(v) != [3]int{} || moved != ix.Size || files != ix.FileCount {
		t.Fatal("clean package:", counts(v), moved, ix.Size, files, ix.FileCount)
	}
	if n := Extra(context.Background(), ix, g.Dir); n != 0 {
		t.Fatal("extra", n)
	}

	// The same length and date, one different byte in the middle of a big file.
	huge := filepath.Join(g.Dir, "data", "huge.pak")
	st, err := os.Stat(huge)
	must(t, err)
	flip(t, huge, 41_000_000)
	must(t, os.Chtimes(huge, st.ModTime(), st.ModTime()))
	must(t, os.Remove(filepath.Join(g.Dir, "empty.txt")))
	must(t, os.WriteFile(filepath.Join(g.Dir, "zz", "last-empty"), []byte("x"), 0o644))
	must(t, os.WriteFile(filepath.Join(g.Dir, "new.txt"), nil, 0o644))
	v, _, _ = verify(t, ix, g.Dir, ds)
	if counts(v) != [3]int{0, 2, 1} || v.Files(Changed)[0] != "data/huge.pak" || v.Files(Missing)[0] != "empty.txt" {
		t.Fatal(v.bad)
	}
	if n := Extra(context.Background(), ix, g.Dir); n != 1 {
		t.Fatal("extra", n)
	}
	// Without the game on this computer only checksums count.
	if v, _, _ = verify(t, ix, "", ds); counts(v) != [3]int{} {
		t.Fatal(v.bad)
	}

	// A damaged byte in the data, on the second drive.
	g, ix, ds = setup()
	second := Scan(ds)[1].Dir
	flip(t, filepath.Join(second, volumeName(2, 0)), 5_000_000)
	if v, _, _ = verify(t, ix, g.Dir, ds); len(v.Files(Damaged)) == 0 || len(v.Files(Changed)) != 0 {
		t.Fatal(v.bad)
	}
	// A volume that lost its end.
	must(t, os.Truncate(filepath.Join(second, volumeName(2, 0)), 3_000_000))
	if v, _, _ = verify(t, ix, g.Dir, ds); len(v.Files(Damaged)) < 2 {
		t.Fatal(v.bad)
	}
	// Cleanly cut between blocks: every block that is there is fine, the rest is gone.
	must(t, os.Truncate(filepath.Join(second, volumeName(2, 0)), 0))
	if v, _, _ = verify(t, ix, g.Dir, ds); len(v.Files(Damaged)) < 2 {
		t.Fatal(v.bad)
	}
}

func flip(t *testing.T, path string, at int64) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	must(t, err)
	defer f.Close()
	var x [1]byte
	_, err = f.ReadAt(x[:], at)
	must(t, err)
	x[0] ^= 4
	_, err = f.WriteAt(x[:], at)
	must(t, err)
}

func TestUncachedReader(t *testing.T) {
	for _, n := range []int{0, 1, 4095, 4096, 1 << 20, 1<<20 + 1, 3<<20 + 777} {
		want := make([]byte, n)
		rand.New(rand.NewSource(int64(n))).Read(want)
		p := filepath.Join(t.TempDir(), "f")
		must(t, os.WriteFile(p, want, 0o644))
		f, err := openUncached(p)
		must(t, err)
		got, err := io.ReadAll(f)
		must(t, err)
		must(t, f.Close())
		if !bytes.Equal(got, want) {
			t.Fatalf("%d bytes: got %d", n, len(got))
		}
	}
}
