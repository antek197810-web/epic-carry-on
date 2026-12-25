//go:build windows

package pack

import (
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// uncached reads a file with FILE_FLAG_NO_BUFFERING. Right after a copy Windows still has the
// data in memory, and an ordinary read would praise a stick that never stored it. Such reads
// must be aligned in memory, offset and length; 4096 satisfies every drive.
type uncached struct {
	h    windows.Handle
	path string
	buf  []byte
	have []byte
	eof  bool
}

const sector = 4096

func openUncached(path string) (io.ReadCloser, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_NO_BUFFERING|windows.FILE_FLAG_SEQUENTIAL_SCAN, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	raw := make([]byte, 1<<20+sector)
	skip := int(-uintptr(unsafe.Pointer(&raw[0])) & (sector - 1))
	return &uncached{h: h, path: path, buf: raw[skip : skip+1<<20]}, nil
}

func (u *uncached) Read(b []byte) (int, error) {
	if len(u.have) == 0 {
		if u.eof {
			return 0, io.EOF
		}
		var n uint32
		err := windows.ReadFile(u.h, u.buf, &n, nil)
		if err != nil && err != windows.ERROR_HANDLE_EOF {
			return 0, &os.PathError{Op: "read", Path: u.path, Err: err}
		}
		u.eof = int(n) < len(u.buf) // the offset is no longer aligned after a short read
		if n == 0 {
			return 0, io.EOF
		}
		u.have = u.buf[:n]
	}
	n := copy(b, u.have)
	u.have = u.have[n:]
	return n, nil
}

func (u *uncached) Close() error { return windows.CloseHandle(u.h) }
