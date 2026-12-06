//go:build !windows

package ui

import (
	"io"
	"os"
)

// IsTerminal reports whether w is backed by an interactive terminal character device.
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

// EnableANSI checks whether w supports ANSI escape sequences.
func EnableANSI(w io.Writer) bool {
	return IsTerminal(w)
}
