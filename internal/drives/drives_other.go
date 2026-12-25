//go:build !windows

package drives

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// List treats every folder inside EPICCARRYON_DRIVES as a removable volume (tests and UI preview).
// The folder name is the label; names that start with "int-" act as internal disks.
func List() []Drive {
	out := []Drive{}
	root := os.Getenv("EPICCARRYON_DRIVES")
	if root == "" {
		return out
	}
	es, _ := os.ReadDir(root)
	for _, e := range es {
		p := filepath.Join(root, e.Name())
		if st, err := os.Stat(p); err != nil || !st.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		free, total := Space(p)
		out = append(out, Drive{Path: p, Label: e.Name(), FS: "exFAT", Serial: e.Name(), Free: free, Total: total, External: !strings.HasPrefix(e.Name(), "int-")})
	}
	return out
}

// Space returns the free and total bytes of the volume that holds path.
func Space(path string) (free, total int64) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0
	}
	return int64(st.Bavail) * int64(st.Bsize), int64(st.Blocks) * int64(st.Bsize)
}
