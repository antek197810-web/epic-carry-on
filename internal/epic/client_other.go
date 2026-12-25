//go:build !windows

package epic

import (
	"os"
	"path/filepath"
)

// The launcher can only be controlled on Windows. On other systems these functions work on the
// folder in EPICCARRYON_DATA, which is how the tests and the interface preview run.

func Find() Install {
	d := os.Getenv("EPICCARRYON_DATA")
	if d == "" || !isDir(d) {
		return Install{}
	}
	in := Install{Kind: V2, Data: d, Exe: filepath.Join(d, "launcher")}
	if isDir(in.items()) {
		in.Kind = V1
	}
	return in
}

func DefaultFolder(in Install) string { return filepath.Join(filepath.Dir(in.Data), "Epic Games") }

func mark(n string) string { return filepath.Join(Find().Data, n) }

func Running() bool             { return isFile(mark(".running")) }
func GameRunning([]string) bool { return isFile(mark(".game")) }
func Close(Install) {
	if !isFile(mark(".tray")) { // .tray: the window closes, the program stays
		_ = os.Remove(mark(".running"))
	}
}
func Kill(Install)        { _ = os.Remove(mark(".running")) }
func Start(Install) error { return os.WriteFile(mark(".running"), nil, 0o644) }
