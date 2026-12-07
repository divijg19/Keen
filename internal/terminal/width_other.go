//go:build !linux

package terminal

import (
	"os"
	"strconv"
)

// Width returns the configured terminal width, falling back to 80 on
// platforms without the unix ioctl path.
func Width() int {
	if c := os.Getenv("COLUMNS"); c != "" {
		if n, err := strconv.Atoi(c); err == nil && n > 0 {
			return n
		}
	}
	return 80
}

// Height returns the configured terminal height, falling back to 24 on
// platforms without the unix ioctl path.
func Height() int {
	if c := os.Getenv("LINES"); c != "" {
		if n, err := strconv.Atoi(c); err == nil && n > 0 {
			return n
		}
	}
	return 24
}
