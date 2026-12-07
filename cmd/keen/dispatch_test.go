package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestAppletName(t *testing.T) {
	cases := map[string]string{
		"keen":                "keen",
		"/usr/local/bin/keen": "keen",
		"gid":                 "gid",
		"/usr/bin/gid":        "gid",
		"gid.exe":             "gid",
		"GID":                 "gid",
		"gcl":                 "gcl",
		"gn":                  "gn",
		"something-else":      "keen",
	}
	for argv0, want := range cases {
		if got := appletName(argv0); got != want {
			t.Errorf("appletName(%q) = %q, want %q", argv0, got, want)
		}
	}
}

func TestDispatchGidAppletAndSubcommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv0 string
		args  []string
	}{
		{"applet link", "/usr/local/bin/gid", []string{"--help"}},
		{"subcommand", "keen", []string{"gid", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := captureStdout(t, func() int {
				return dispatch(tc.argv0, tc.args)
			})
			if code != 0 {
				t.Errorf("exit = %d, want 0", code)
			}
			if !strings.Contains(out, "Git and GitHub identity diagnostics.") {
				t.Errorf("output missing gid help: %q", out)
			}
		})
	}
}

func TestDispatchUnimplementedApplet(t *testing.T) {
	for _, argv0 := range []string{"gcl", "gn"} {
		if code := dispatch(argv0, nil); code != 2 {
			t.Errorf("dispatch(%q) = %d, want 2", argv0, code)
		}
	}
	if code := dispatch("keen", []string{"gn"}); code != 2 {
		t.Errorf("dispatch(keen gn) = %d, want 2", code)
	}
}

func TestDispatchKeenFallback(t *testing.T) {
	code, out := captureStdout(t, func() int {
		return dispatch("keen", []string{"-version"})
	})
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	if !strings.HasPrefix(out, "keen ") {
		t.Errorf("version output = %q", out)
	}
}

// captureStdout swaps os.Stdout for a pipe around fn so dispatch-level tests can
// assert what an applet printed without depending on the test runner's stdout.
func captureStdout(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = old }()

	code := fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return code, string(data)
}
