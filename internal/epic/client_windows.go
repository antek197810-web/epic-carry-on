//go:build windows

package epic

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const process = "EpicGamesLauncher.exe" // both launchers use this name

func local() string { return os.Getenv("LOCALAPPDATA") }

func programData() string {
	if p := os.Getenv("PROGRAMDATA"); p != "" {
		return p
	}
	return `C:\ProgramData`
}

// Find locates the launcher and its data.
func Find() Install {
	v2 := Install{Kind: V2, Data: filepath.Join(local(), "com.epicgames.eglv2"), Exe: filepath.Join(local(), `Epic Games\Launcher`, process)}
	v1 := Install{Kind: V1, Data: filepath.Join(programData(), `Epic\EpicGamesLauncher\Data`)}
	h := handler()
	old := func(p string) bool { return strings.Contains(strings.ToLower(p), `\portal\binaries\`) }
	if !isFile(v2.Exe) {
		v2.Exe = ""
		if h != "" && !old(h) {
			v2.Exe = h
		}
	}
	for _, p := range []string{h,
		`C:\Program Files (x86)\Epic Games\Launcher\Portal\Binaries\Win64\` + process,
		`C:\Program Files (x86)\Epic Games\Launcher\Portal\Binaries\Win32\` + process,
		`C:\Program Files\Epic Games\Launcher\Portal\Binaries\Win64\` + process,
	} {
		if old(p) && isFile(p) {
			v1.Exe = p
			break
		}
	}
	// Data can outlive its launcher, so an installed program counts for more than a folder.
	switch {
	case v2.Exe != "":
		return v2
	case v1.Exe != "":
		return v1
	case isFile(v2.log()):
		return v2
	case isDir(v1.items()):
		return v1
	}
	return Install{}
}

// handler returns the program registered for com.epicgames.launcher:// links.
func handler() string {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, `com.epicgames.launcher\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, err := k.GetStringValue("")
	if err != nil {
		return ""
	}
	if strings.HasPrefix(s, `"`) {
		s, _, _ = strings.Cut(s[1:], `"`)
	} else if i := strings.Index(strings.ToLower(s), ".exe"); i >= 0 {
		s = s[:i+4]
	}
	if strings.EqualFold(filepath.Base(s), process) && isFile(s) {
		return s
	}
	return ""
}

// DefaultFolder is where the launcher puts games unless told otherwise.
func DefaultFolder(in Install) string {
	if in.Kind == V1 {
		return `C:\Program Files\Epic Games`
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Epic Games")
}

func pids() []uint32 {
	var out []uint32
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), process) {
			out = append(out, e.ProcessID)
		}
	}
	return out
}

// GameRunning reports whether a program from one of the folders is running.
func GameRunning(dirs []string) bool {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		var buf [1 << 12]uint16
		n := uint32(len(buf))
		err = windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		windows.CloseHandle(h)
		if err != nil {
			continue
		}
		exe := strings.ToLower(windows.UTF16ToString(buf[:n]))
		for _, d := range dirs {
			if strings.HasPrefix(exe, strings.ToLower(filepath.Clean(d))+`\`) {
				return true
			}
		}
	}
	return false
}

// Running reports whether the launcher is alive, also when it only sits in the tray.
func Running() bool { return len(pids()) > 0 }

var (
	user32         = windows.NewLazySystemDLL("user32.dll")
	pEnumWindows   = user32.NewProc("EnumWindows")
	pWindowProcess = user32.NewProc("GetWindowThreadProcessId")
	pIsVisible     = user32.NewProc("IsWindowVisible")
	pPostMessage   = user32.NewProc("PostMessageW")

	closeTargets map[uint32]bool
	closeWindow  = windows.NewCallback(func(h, _ uintptr) uintptr {
		var pid uint32
		pWindowProcess.Call(h, uintptr(unsafe.Pointer(&pid)))
		if v, _, _ := pIsVisible.Call(h); v != 0 && closeTargets[pid] {
			pPostMessage.Call(h, 0x0010, 0, 0) // WM_CLOSE
		}
		return 1
	})
)

// Close asks the launcher's windows to close, as if the user had pressed X.
func Close(Install) {
	closeTargets = map[uint32]bool{}
	for _, p := range pids() {
		closeTargets[p] = true
	}
	if len(closeTargets) > 0 {
		pEnumWindows.Call(closeWindow, 0)
	}
}

// Kill ends the launcher. It is used only when the user asked for it.
func Kill(Install) {
	for _, p := range pids() {
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, p); err == nil {
			_ = windows.TerminateProcess(h, 0)
			windows.CloseHandle(h)
		}
	}
}

// Start launches the launcher.
func Start(in Install) error {
	if in.Exe == "" {
		return ErrNoLauncher
	}
	c := exec.Command(in.Exe)
	c.Dir = filepath.Dir(in.Exe)
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}
