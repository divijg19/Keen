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

func TestDispatchGclAppletAndSubcommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv0 string
		args  []string
	}{
		{"applet link", "/usr/local/bin/gcl", []string{"--help"}},
		{"subcommand", "keen", []string{"gcl", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := captureStdout(t, func() int {
				return dispatch(tc.argv0, tc.args)
			})
			if code != 0 {
				t.Errorf("exit = %d, want 0", code)
			}
			if !strings.Contains(out, "Usage: gcl") {
				t.Errorf("output missing gcl help: %q", out)
			}
		})
	}
}

func TestDispatchGnAppletAndSubcommand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv0 string
		args  []string
	}{
		{"applet link", "/usr/local/bin/gn", []string{"--help"}},
		{"subcommand", "keen", []string{"gn", "--help"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := captureStdout(t, func() int {
				return dispatch(tc.argv0, tc.args)
			})
			if code != 0 {
				t.Errorf("exit = %d, want 0", code)
			}
			if !strings.Contains(out, "Usage: gn") {
				t.Errorf("output missing gn help: %q", out)
			}
		})
	}
}

func TestHelpListsApplets(t *testing.T) {
	code, out := captureStdout(t, func() int {
		return run([]string{"-h"})
	})
	if code != 0 {
		t.Errorf("exit = %d, want 0", code)
	}
	for _, want := range []string{"Applets", "gid", "gcl", "gn"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q:\n%s", want, out)
		}
	}
}

func TestDispatchAppletVersion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		argv0 string
		args  []string
		want  string
	}{
		{"gid link", "gid", []string{"--version"}, "gid"},
		{"gcl subcommand", "keen", []string{"gcl", "-version"}, "gcl"},
		{"uppercase gn", "keen", []string{"GN", "--version"}, "gn"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out := captureStdout(t, func() int {
				return dispatch(tc.argv0, tc.args)
			})
			if code != 0 {
				t.Errorf("exit = %d, want 0", code)
			}
			if want := tc.want + " " + version + "\n"; out != want {
				t.Errorf("output = %q, want %q", out, want)
			}
		})
	}
}

func TestDispatchSubcommandIsCaseInsensitive(t *testing.T) {
	code, out := captureStdout(t, func() int {
		return dispatch("keen", []string{"GID", "--help"})
	})
	if code != 0 || !strings.Contains(out, "Git and GitHub identity diagnostics.") {
		t.Errorf("exit = %d, output = %q", code, out)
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
