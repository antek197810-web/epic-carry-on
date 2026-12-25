package pack

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"epiccarryon/internal/epic"
)

// BuildIndex lists every file of an installed game.
func BuildIndex(ctx context.Context, g epic.Game, onFile func(name string)) (*Index, string, error) {
	id := make([]byte, 6)
	if _, err := rand.Read(id); err != nil {
		return nil, "", err
	}
	ix := &Index{Info: Info{
		Format: FormatVersion, Set: hex.EncodeToString(id), AppID: g.ID, Name: g.Name,
		InstallDir: g.InstallDir(), Version: g.Version, Created: time.Now().UTC().Truncate(time.Second),
	}, Records: g.Records}
	root := g.Dir
	if real, err := filepath.EvalSymlinks(root); err == nil { // the whole game may live behind a junction
		root = real
	}

	filled := map[string]bool{} // folders that contain something
	var dirs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			dirs = append(dirs, rel)
			filled[parent(rel)] = true
			return nil
		}
		if !d.Type().IsRegular() { // links and junctions stay behind, but the user is told
			ix.Skipped = append(ix.Skipped, rel)
			filled[parent(rel)] = true
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		filled[parent(rel)] = true
		ix.Files = append(ix.Files, File{Path: rel, Size: st.Size(), Time: st.ModTime().Unix()})
		ix.Size += st.Size()
		if onFile != nil {
			onFile(rel)
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if len(ix.Files) == 0 {
		return nil, "", ErrNothingHere
	}
	for _, d := range dirs {
		if !filled[d] {
			ix.Dirs = append(ix.Dirs, d)
		}
	}
	ix.FileCount = len(ix.Files)
	if err := ix.Validate(); err != nil {
		return nil, "", err
	}
	return ix, root, nil
}

func parent(rel string) string {
	if i := strings.LastIndexByte(rel, '/'); i >= 0 {
		return rel[:i]
	}
	return ""
}

func (in Info) dirName() string { return in.AppID + "-" + in.Set }

// SetDir is the package folder on a drive.
func SetDir(drive string, in Info) string { return filepath.Join(drive, Folder, in.dirName()) }

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func readJSON(path string, limit int64, v any) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() > limit {
		return ErrCorrupt
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, v) != nil {
		return ErrCorrupt
	}
	return nil
}

// Found is what one drive holds of a package.
type Found struct {
	Info
	Dir   string
	Drive string
	Parts []Part
}

// Scan looks for packages on the given drive roots.
func Scan(drives []string) []Found {
	out := []Found{}
	for _, d := range drives {
		out = append(out, scanFolder(d, filepath.Join(d, Folder))...)
	}
	return out
}

func scanFolder(drive, folder string) (out []Found) {
	es, _ := os.ReadDir(folder)
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		f := Found{Dir: filepath.Join(folder, e.Name()), Drive: drive}
		if readJSON(filepath.Join(f.Dir, "info.json"), 1<<20, &f.Info) != nil ||
			!validSet(f.Set) || !epic.ValidApp(f.AppID) || f.dirName() != e.Name() {
			continue
		}
		names, _ := filepath.Glob(filepath.Join(globEscape(f.Dir), "part-*.json"))
		sort.Strings(names)
		for _, n := range names {
			var p Part
			if readJSON(n, 1<<20, &p) == nil && p.Set == f.Set && p.Part > 0 && p.End > p.Start && p.Volumes > 0 {
				f.Parts = append(f.Parts, p)
			}
		}
		out = append(out, f)
	}
	return out
}

func globEscape(p string) string {
	if os.PathSeparator == '\\' {
		return strings.ReplaceAll(p, "[", "[[]")
	}
	return strings.NewReplacer("[", `\[`, "*", `\*`, "?", `\?`).Replace(p)
}

// LoadIndex reads and validates the full index of a package.
func LoadIndex(dir string) (*Index, error) {
	var ix Index
	if err := readJSON(filepath.Join(dir, "index.json"), 1<<30, &ix); err != nil {
		return nil, err
	}
	return &ix, ix.Validate()
}

// Remove deletes a package folder and, when nothing else is left in it, the EpicCarryOn folder.
func Remove(dir string) error {
	if filepath.Base(filepath.Dir(dir)) != Folder {
		return ErrUnsafePath
	}
	err := os.RemoveAll(dir)
	_ = os.Remove(filepath.Dir(dir)) // only succeeds when empty
	return err
}
