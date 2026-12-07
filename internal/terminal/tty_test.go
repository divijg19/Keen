package terminal

import (
	"os"
	"testing"
)

func TestIsCharDevice(t *testing.T) {
	if IsCharDevice(nil) {
		t.Error("nil must not be a character device")
	}
	file, err := os.CreateTemp(t.TempDir(), "regular")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if IsCharDevice(file) {
		t.Error("regular file must not be a character device")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	defer func() { _ = w.Close() }()
	if IsCharDevice(r) {
		t.Error("pipe must not be a character device")
	}
}

func TestWidthHeightFallback(t *testing.T) {
	// Replace stdin with a pipe so the Linux ioctl path cannot succeed and the
	// environment fallback is deterministic on any developer terminal.
	old := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = r
	defer func() {
		os.Stdin = old
		_ = r.Close()
		_ = w.Close()
	}()

	t.Setenv("COLUMNS", "123")
	t.Setenv("LINES", "45")
	if got := Width(); got != 123 {
		t.Errorf("Width = %d, want 123", got)
	}
	if got := Height(); got != 45 {
		t.Errorf("Height = %d, want 45", got)
	}

	t.Setenv("COLUMNS", "")
	t.Setenv("LINES", "")
	if got := Width(); got != 80 {
		t.Errorf("default Width = %d, want 80", got)
	}
	if got := Height(); got != 24 {
		t.Errorf("default Height = %d, want 24", got)
	}
}
