//go:build windows

package app

import "golang.org/x/sys/windows"

var setExecutionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// keepAwake resets the idle timer so the computer doesn't fall asleep half-way through a copy.
func keepAwake() { _, _, _ = setExecutionState.Call(1) } // ES_SYSTEM_REQUIRED

func slow(int64) {}
