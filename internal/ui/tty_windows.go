//go:build windows

package ui

import (
	"io"
	"os"
	"syscall"
	"unsafe"
)

const enableVirtualTerminalProcessing = 0x0004

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	getConsoleMode = kernel32.NewProc("GetConsoleMode")
	setConsoleMode = kernel32.NewProc("SetConsoleMode")
)

// IsTerminal reports whether w is backed by an interactive Windows console.
func IsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

// EnableANSI attempts to enable VT100 escape processing on Windows consoles.
func EnableANSI(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || !IsTerminal(w) {
		return false
	}
	handle := syscall.Handle(f.Fd())
	var mode uint32
	r1, _, _ := getConsoleMode.Call(uintptr(handle), uintptr(unsafe.Pointer(&mode)))
	if r1 == 0 {
		// Still allow ANSI in mintty/Git Bash/Windows Terminal when TERM is set
		return os.Getenv("WT_SESSION") != "" || os.Getenv("TERM") != ""
	}
	if mode&enableVirtualTerminalProcessing != 0 {
		return true
	}
	r2, _, _ := setConsoleMode.Call(uintptr(handle), uintptr(mode|enableVirtualTerminalProcessing))
	return r2 != 0
}
