// Package terminal provides minimal terminal-capability detection using only
// the standard library. It is shared by the workspace and identity commands so
// that "is this stream a terminal?" has exactly one implementation.
package terminal

import (
	"io"
	"os"
)

// IsCharDevice reports whether f is attached to a character device (a real
// terminal) rather than a pipe, file, or other redirected stream.
func IsCharDevice(f *os.File) bool {
	if f == nil {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// IsStdinTerminal reports whether stdin is a terminal. It is the gate between
// interactive browsing and deterministic one-shot output.
func IsStdinTerminal() bool {
	return IsCharDevice(os.Stdin)
}

// IsStdoutTerminal reports whether stdout is a terminal. Control sequences and
// color are presentation concerns and are emitted only when this is true.
func IsStdoutTerminal() bool {
	return IsCharDevice(os.Stdout)
}

// IsTerminalWriter reports whether w is backed by a terminal. Writers that are
// not *os.File (buffers, pipes in tests) are never terminals.
func IsTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && IsCharDevice(f)
}
