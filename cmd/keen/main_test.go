package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/divijg19/Keen/internal/keen"
)

// TestRunExitCodes pins the process contract: flag errors fail non-zero,
// help and version succeed, all without touching the filesystem.
func TestRunExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"flag error", []string{"--nope"}, 1},
		{"help", []string{"-h"}, 0},
		{"version", []string{"-version"}, 0},
		{"unexpected positional", []string{"extra"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := run(tc.args); got != tc.want {
				t.Errorf("run(%v) = %d, want %d", tc.args, got, tc.want)
			}
		})
	}
}

// TestRunDeletedWorkingDirExitCode pins that an unusable invocation
// directory is a fatal failure: Getwd fails, so run reports non-zero
// before discovery or presentation runs.
func TestRunDeletedWorkingDirExitCode(t *testing.T) {
	prev, err := os.Getwd()
	if err != nil {
		t.Skipf("working directory already unusable: %v", err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(prev); err != nil {
			t.Fatalf("restore working directory: %v", err)
		}
	}()
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if got := run(nil); got == 0 {
		t.Error("run in a deleted working directory must fail non-zero")
	}
}

// TestExecuteNonexistentRootExitCode pins that failed traversal is fatal:
// Discover reports the error and execute returns non-zero instead of an
// empty successful report.
func TestExecuteNonexistentRootExitCode(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-dir")
	if got := execute(missing, nil); got == 0 {
		t.Errorf("execute(%q) must fail non-zero", missing)
	}
}

func TestParseArgsModeSelection(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantErr bool
		rich    bool
		inter   bool
	}{
		{name: "default is canonical", args: nil, rich: false, inter: false},
		{name: "rich via -r", args: []string{"-r"}, rich: true, inter: false},
		{name: "interactive via -i", args: []string{"-i"}, rich: false, inter: true},
		{name: "rich long form", args: []string{"--r=false", "-i"}, rich: false, inter: true},
		{name: "overlap rejected", args: []string{"-r", "-i"}, wantErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts, err := parseArgs(c.args)
			if c.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (opts=%+v)", opts)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if opts.Rich != c.rich {
				t.Errorf("Rich = %v, want %v", opts.Rich, c.rich)
			}
			if opts.Interactive != c.inter {
				t.Errorf("Interactive = %v, want %v", opts.Interactive, c.inter)
			}
		})
	}
}

func TestParseArgsSelectionInvariance(t *testing.T) {
	// Selection flags must behave identically regardless of presentation mode.
	for _, mode := range [][]string{nil, {"-r"}, {"-i"}} {
		opts, err := parseArgs(append([]string{"--clean", "--recent", "7d"}, mode...))
		if err != nil {
			t.Fatalf("mode %v: unexpected error: %v", mode, err)
		}
		if !opts.ShowClean || !opts.HasRecent {
			t.Errorf("mode %v: selection flags not applied: %+v", mode, opts)
		}
		if opts.Rich != (len(mode) == 1 && mode[0] == "-r") {
			t.Errorf("mode %v: unexpected Rich value", mode)
		}
		if opts.Interactive != (len(mode) == 1 && mode[0] == "-i") {
			t.Errorf("mode %v: unexpected Interactive value", mode)
		}
	}
}

func TestParseArgsRecentValidation(t *testing.T) {
	if _, err := parseArgs([]string{"--recent", "7d"}); err != nil {
		t.Errorf("valid --recent should not error: %v", err)
	}
	if _, err := parseArgs([]string{"--recent", "not-a-duration"}); err == nil {
		t.Errorf("invalid --recent should error")
	}
}

func TestParseArgsInvalidFlag(t *testing.T) {
	if _, err := parseArgs([]string{"--nope"}); err == nil {
		t.Errorf("unknown flag should error")
	}
}

// TestParseArgsRejectsCompactWithModes pins the grammar rule: --compact
// is a modifier of the canonical report and must be rejected alongside any
// presentation mode, before discovery or enrichment runs.
func TestParseArgsRejectsCompactWithModes(t *testing.T) {
	for _, args := range [][]string{
		{"-r", "--compact"},
		{"--compact", "-r"},
		{"-i", "--compact"},
		{"--compact", "-i"},
	} {
		if opts, err := parseArgs(args); err == nil {
			t.Errorf("args %v should error, got opts=%+v", args, opts)
		}
	}
}

// TestParseArgsRejectsCombinedShortFlags pins the existing Go flag-package
// behavior: combined short flags are not a supported syntax and fail at parse
// time without producing a report.
func TestParseArgsRejectsCombinedShortFlags(t *testing.T) {
	for _, args := range [][]string{{"-ri"}, {"-ir"}} {
		opts, err := parseArgs(args)
		if err == nil {
			t.Errorf("combined short flags %v must not parse, got opts=%+v", args, opts)
		}
	}
}

func TestParseArgsCompactRemainsCanonicalOnly(t *testing.T) {
	// Canonical combinations stay valid.
	for _, args := range [][]string{
		{"--compact"},
		{"--clean", "--compact"},
		{"--dirty", "--compact"},
		{"--recent", "7d", "--compact"},
	} {
		if _, err := parseArgs(args); err != nil {
			t.Errorf("args %v must remain valid: %v", args, err)
		}
	}
	// Selection flags remain valid with modes.
	for _, mode := range []string{"-r", "-i"} {
		if _, err := parseArgs([]string{mode, "--dirty"}); err != nil {
			t.Errorf("%s --dirty must remain valid: %v", mode, err)
		}
	}
}

// TestInteractiveNonTTYNoEscape verifies the portability contract: with stdin
// redirected to a pipe (not a terminal), `keen -i` emits exactly one one-shot
// List render with no terminal escape/control sequences and exits normally.
// The subprocess re-executes the test binary with a helper flag so it observes
// a real non-terminal stdin via os.Stdin.
func TestInteractiveNonTTYNoEscape(t *testing.T) {
	if os.Getenv("KEEN_NONTTY_HELPER") == "1" {
		keen.Browse([]keen.Repository{{Name: "peony"}}, 1)
		os.Exit(0)
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run=TestInteractiveNonTTYNoEscape")
	cmd.Env = append(os.Environ(), "KEEN_NONTTY_HELPER=1")
	cmd.Stdin = strings.NewReader("")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("subprocess failed: %v\nstderr: %s", err, errb.String())
	}

	if out.Len() == 0 {
		t.Fatal("expected one-shot List output, got none")
	}
	if hasControlSequence(out.String()) {
		t.Fatalf("terminal escape/control sequence leaked into non-TTY output: %q", out.String())
	}
	if !strings.Contains(out.String(), "KEEN › REPOSITORIES") {
		t.Errorf("one-shot output missing List header: %q", out.String())
	}
}

func TestVersionLineDefault(t *testing.T) {
	if version != "dev" {
		t.Errorf("default version = %q, want %q", version, "dev")
	}
	if got := versionLine(); got != "keen dev" {
		t.Errorf("versionLine() = %q, want %q", got, "keen dev")
	}
}

func TestVersionLineInjected(t *testing.T) {
	// The Go linker injects the release identity into the package-level
	// version variable; test that the injected value is honored.
	orig := version
	version = "v0.7.2"
	defer func() { version = orig }()
	if got := versionLine(); got != "keen v0.7.2" {
		t.Errorf("versionLine() = %q, want %q", got, "keen v0.7.2")
	}
}

func TestParseArgsVersion(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}} {
		opts, err := parseArgs(args)
		if err != nil {
			t.Errorf("parseArgs(%v) unexpected error: %v", args, err)
			continue
		}
		if !opts.PrintVersion {
			t.Errorf("parseArgs(%v) PrintVersion = false, want true", args)
		}
	}
}

// TestVersionNoRepoWork re-executes the real binary with `-version` and asserts
// it prints exactly the version line with no repository-discovery/report
// output. It runs from the module root, which contains a Git repository; if
// -version triggered discovery, a report would be emitted.
func TestVersionNoRepoWork(t *testing.T) {
	if os.Getenv("KEEN_VERSION_HELPER") == "1" {
		os.Args = []string{"keen", "-version"}
		main()
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run=TestVersionNoRepoWork")
	cmd.Env = append(os.Environ(), "KEEN_VERSION_HELPER=1")
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("subprocess failed: %v\nstderr: %s", err, errb.String())
	}
	if got := out.String(); got != "keen dev\n" {
		t.Errorf("subprocess output = %q, want exactly %q (no discovery/report)", got, "keen dev\n")
	}
}
