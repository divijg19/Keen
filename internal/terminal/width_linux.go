//go:build linux

package terminal

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

// winsize mirrors struct winsize from the Linux terminal headers.
type winsize struct {
	Row, Col, Xpixel, Ypixel uint16
}

const tiocgwinsz = 0x5413

// Width returns the terminal width in columns, preferring the terminal size
// of stdin, then COLUMNS, then a conventional 80.
func Width() int {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), tiocgwinsz, uintptr(unsafe.Pointer(&ws)))
	if errno == 0 && ws.Col > 0 {
		return int(ws.Col)
	}
	if c := os.Getenv("COLUMNS"); c != "" {
		if n, err := strconv.Atoi(c); err == nil && n > 0 {
			return n
		}
	}
	return 80
}

// Height returns the terminal height in rows, preferring the terminal size
// of stdin, then LINES, then a conventional 24.
func Height() int {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdin.Fd(), tiocgwinsz, uintptr(unsafe.Pointer(&ws)))
	if errno == 0 && ws.Row > 0 {
		return int(ws.Row)
	}
	if c := os.Getenv("LINES"); c != "" {
		if n, err := strconv.Atoi(c); err == nil && n > 0 {
			return n
		}
	}
	return 24
}
