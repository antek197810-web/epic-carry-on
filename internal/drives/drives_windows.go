//go:build windows

package drives

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const ioctlStorageQueryProperty = 0x002D1400

func init() {
	// No "There is no disk in the drive" pop-ups for empty card readers.
	windows.SetErrorMode(windows.SEM_FAILCRITICALERRORS | windows.SEM_NOOPENFILEERRORBOX)
}

// List returns all mounted local volumes.
func List() []Drive {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	sys := strings.ToUpper(os.Getenv("SystemDrive"))
	out := []Drive{}
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		letter := string(rune('A' + i))
		root := letter + `:\`
		p, _ := windows.UTF16PtrFromString(root)
		t := windows.GetDriveType(p)
		if t != windows.DRIVE_REMOVABLE && t != windows.DRIVE_FIXED {
			continue
		}
		var label, fs [windows.MAX_PATH + 1]uint16
		var serial, maxLen, flags uint32
		if windows.GetVolumeInformation(p, &label[0], uint32(len(label)), &serial, &maxLen, &flags, &fs[0], uint32(len(fs))) != nil {
			continue // empty reader or unformatted volume
		}
		d := Drive{
			Path:   root,
			Label:  windows.UTF16ToString(label[:]),
			FS:     windows.UTF16ToString(fs[:]),
			Serial: fmt.Sprintf("%08X", serial),
			System: strings.ToUpper(letter+":") == sys,
		}
		d.Free, d.Total = Space(root)
		if d.Total == 0 {
			continue
		}
		d.External = !d.System && (t == windows.DRIVE_REMOVABLE || externalBus(letter))
		out = append(out, d)
	}
	return out
}

// Space returns the free and total bytes of the volume that holds path.
func Space(path string) (free, total int64) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	var avail, tot, totFree uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, &tot, &totFree) != nil {
		return 0, 0
	}
	return int64(avail), int64(tot)
}

// externalBus asks the storage driver how the disk is attached. USB hard disks and SSDs
// report themselves as "fixed", so the drive type alone is not enough.
func externalBus(letter string) bool {
	p, _ := windows.UTF16PtrFromString(`\\.\` + letter + `:`)
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	query := struct {
		PropertyID, QueryType uint32
		Extra                 [4]byte
	}{}
	var buf [1024]byte
	var n uint32
	err = windows.DeviceIoControl(h, ioctlStorageQueryProperty,
		(*byte)(unsafe.Pointer(&query)), uint32(unsafe.Sizeof(query)), &buf[0], uint32(len(buf)), &n, nil)
	if err != nil || n < 32 {
		return false
	}
	// STORAGE_DEVICE_DESCRIPTOR.BusType: 4 = 1394, 7 = USB, 12 = SD, 13 = MMC
	switch *(*uint32)(unsafe.Pointer(&buf[28])) {
	case 4, 7, 12, 13:
		return true
	}
	return false
}
