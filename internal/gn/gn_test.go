package gn

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gnEnv(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	writeGlobal(t, "[gid \"profile.tester\"]\n\tsshHost = github-test\n[gid]\n\tdefaultProfile = tester\n")
	return t.TempDir()
}

func writeGlobal(t *testing.T, content string) {
	t.Helper()
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// gitOutput returns stdout even when Git exits non-zero (for negative lookups).
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, _ := cmd.Output()
	return strings.TrimSpace(string(out))
}

func gnDeps() deps {
	d := defaultDeps()
	d.resolveSSH = func(host, user, port string) (string, error) {
		return "hostname github.com\n", nil
	}
	return d
}

func runGN(t *testing.T, base string, d deps, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunIn(base, args, &out, &errOut, d)
	return code, out.String(), errOut.String()
}

func TestResolvePath(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, filepath.Join(base, "link")); err != nil {
		t.Fatal(err)
	}
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct{ name, in, want string }{
		{"missing suffix", "missing/deep", filepath.Join(resolvedBase, "missing", "deep")},
		{"symlinked ancestor", "link/new/child", filepath.Join(resolvedBase, "real", "new", "child")},
		{"existing path", ".", resolvedBase},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolvePath(base, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("resolvePath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestRunInCreatesRepository(t *testing.T) {
	base := gnEnv(t)
	target := filepath.Join(base, "my-project")

	code, out, errOut := runGN(t, base, gnDeps(), target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err != nil {
		t.Errorf("repository not created: %v", err)
	}
	remote := gitOutput(t, target, "remote", "get-url", "origin")
	if remote != "git@github-test:tester/my-project.git" {
		t.Errorf("origin = %q", remote)
	}
	for _, want := range []string{"gn", "Initializing", "my-project", "Account", "tester", "Path", "Branch", "Remote", remote} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	// Identity pinning is deliberately not part of gn.
	if got := gitOutput(t, target, "config", "--local", "--get", "user.email"); got != "" {
		t.Errorf("gn must not pin identity locally, got %q", got)
	}
}

func TestRunInNonEmptyDirectory(t *testing.T) {
	base := gnEnv(t)
	target := filepath.Join(base, "existing")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := runGN(t, base, gnDeps(), "--force", target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	if strings.Contains(errOut, "not empty") {
		t.Errorf("--force must not warn about existing content:\n%s", errOut)
	}
	if strings.Contains(out, "not empty") {
		t.Errorf("note must stay on stderr:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err != nil {
		t.Errorf("repository not initialized: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(target, "keep.txt")); err != nil || string(data) != "keep" {
		t.Errorf("existing content changed: %q, %v", data, err)
	}
}

func TestRunInNonEmptyNoteOnlyAfterValidation(t *testing.T) {
	base := gnEnv(t)
	writeGlobal(t, "") // no identity: validation must fail first
	target := filepath.Join(base, "existing")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runGN(t, base, gnDeps(), target)
	if code != 1 {
		t.Errorf("exit = %d, want 1", code)
	}
	if strings.Contains(errOut, "not empty") {
		t.Errorf("non-empty note must not appear before validation succeeds:\n%s", errOut)
	}
}

func TestRunInReadsGlobalNotCallerLocal(t *testing.T) {
	base := gnEnv(t)
	mustGit(t, base, "init", "-q")
	mustGit(t, base, "config", "gid.defaultProfile", "caller")
	target := filepath.Join(base, "child")

	code, _, errOut := runGN(t, base, gnDeps(), target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	remote := gitOutput(t, target, "remote", "get-url", "origin")
	if !strings.Contains(remote, "tester") || strings.Contains(remote, "caller") {
		t.Errorf("origin = %q; caller-local identity must not be inherited", remote)
	}
}

func TestRunInErrors(t *testing.T) {
	cases := []struct {
		name     string
		args     func(base string) []string
		setup    func(t *testing.T, base, target string)
		mutate   func(*deps)
		wantCode int
		wantErr  []string
		wantOut  []string
	}{
		{
			name: "help", args: func(string) []string { return []string{"--help"} },
			wantCode: 0, wantOut: []string{"Usage: gn"},
		},
		{
			name: "no arguments", args: func(string) []string { return nil },
			wantCode: 2, wantErr: []string{"Usage: gn"},
		},
		{
			name: "two arguments", args: func(string) []string { return []string{"a", "b"} },
			wantCode: 2,
		},
		{
			name:     "invalid repository name",
			args:     func(base string) []string { return []string{filepath.Join(base, "bad name")} },
			wantCode: 2, wantErr: []string{"Invalid repository name: bad name"},
		},
		{
			name: "existing repository",
			setup: func(t *testing.T, base, target string) {
				if err := os.MkdirAll(filepath.Join(target, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: 1, wantErr: []string{"Git repository already exists"},
		},
		{
			name: "unreadable identity config",
			setup: func(t *testing.T, base, target string) {
				if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte("[gid\naccount = x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: 1, wantErr: []string{"Could not read identity configuration"},
		},
		{
			name:     "no identity",
			setup:    func(t *testing.T, base, target string) { writeGlobal(t, "") },
			wantCode: 1, wantErr: []string{"Could not resolve GitHub identity"},
		},
		{
			name: "invalid account",
			setup: func(t *testing.T, base, target string) {
				writeGlobal(t, "[gid \"profile.bad_account\"]\n\tsshHost = github-test\n[gid]\n\tdefaultProfile = bad_account\n")
			},
			wantCode: 1, wantErr: []string{"Invalid GitHub account or SSH host"},
		},
		{
			name: "invalid host",
			setup: func(t *testing.T, base, target string) {
				writeGlobal(t, "[gid \"profile.tester\"]\n\tsshHost = -bad\n[gid]\n\tdefaultProfile = tester\n")
			},
			wantCode: 1, wantErr: []string{"Invalid GitHub account or SSH host"},
		},
		{
			name: "alias does not resolve to github",
			mutate: func(d *deps) {
				d.resolveSSH = func(host, user, port string) (string, error) {
					return "hostname evil.example\n", nil
				}
			},
			wantCode: 1, wantErr: []string{"does not resolve to GitHub"},
		},
		{
			name: "alias cannot be resolved",
			mutate: func(d *deps) {
				d.resolveSSH = func(host, user, port string) (string, error) {
					return "", errors.New("ssh: not found")
				}
			},
			wantCode: 1, wantErr: []string{"Could not verify SSH host"},
		},
		{
			name: "git unavailable",
			mutate: func(d *deps) {
				d.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
			},
			wantCode: 127, wantErr: []string{"git is required"},
		},
		{
			name: "init failure",
			mutate: func(d *deps) {
				d.init = func(string) error { return errors.New("boom") }
			},
			wantCode: 1, wantErr: []string{"Git initialization failed"},
		},
		{
			name: "remote failure",
			mutate: func(d *deps) {
				d.addRemote = func(string, string, string) error { return errors.New("boom") }
			},
			wantCode: 1, wantErr: []string{"Could not configure origin", "Repository initialized at"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := gnEnv(t)
			target := filepath.Join(base, "demo")
			if tc.setup != nil {
				tc.setup(t, base, target)
			}
			d := gnDeps()
			if tc.mutate != nil {
				tc.mutate(&d)
			}
			args := []string{target}
			if tc.args != nil {
				args = tc.args(base)
			}

			code, out, errOut := runGN(t, base, d, args...)
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d\nstdout: %s\nstderr: %s", code, tc.wantCode, out, errOut)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(errOut, want) {
					t.Errorf("stderr missing %q:\n%s", want, errOut)
				}
			}
			for _, want := range tc.wantOut {
				if !strings.Contains(out, want) {
					t.Errorf("stdout missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestRunInNonEmptyRequiresForce(t *testing.T) {
	base := gnEnv(t)
	target := filepath.Join(base, "existing")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, errOut := runGN(t, base, gnDeps(), target)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(errOut, "pass --force") {
		t.Fatalf("stderr missing --force hint:\n%s", errOut)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
		t.Fatal("repository was initialized without --force")
	}
}

func TestRunInPrintPath(t *testing.T) {
	base := gnEnv(t)
	target := filepath.Join(base, "silent-project")

	code, out, errOut := runGN(t, base, gnDeps(), "--print-path", target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	resolved, err := resolvePath(base, target)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != resolved {
		t.Fatalf("stdout = %q, want only %q", out, resolved)
	}
}

func TestRunInAccountOverride(t *testing.T) {
	base := gnEnv(t)
	writeGlobal(t, `[gid]
	defaultProfile = tester
[gid "profile.tester"]
	sshHost = github-test
[gid "profile.other"]
	sshHost = github-other
`)
	target := filepath.Join(base, "override-project")

	code, _, errOut := runGN(t, base, gnDeps(), "--account", "other", target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	remote := gitOutput(t, target, "remote", "get-url", "origin")
	if remote != "git@github-other:other/override-project.git" {
		t.Fatalf("origin = %q", remote)
	}
}

func TestRunInHostMustMatchProfile(t *testing.T) {
	base := gnEnv(t)
	writeGlobal(t, `[gid "profile.other"]
	sshHost = github-other
`)
	target := filepath.Join(base, "mismatch")

	code, _, errOut := runGN(t, base, gnDeps(), "--account", "other", "--host", "github-divijg19", target)
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !strings.Contains(errOut, "does not belong to profile") {
		t.Fatalf("stderr = %q", errOut)
	}
	if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
		t.Fatal("repository was initialized despite the host mismatch")
	}
}

func TestRunInTrimsGitSuffixFromOrigin(t *testing.T) {
	base := gnEnv(t)
	target := filepath.Join(base, "project.git")

	code, out, errOut := runGN(t, base, gnDeps(), "--print-path", target)
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut)
	}
	if strings.TrimSpace(out) != target {
		t.Fatalf("stdout = %q, want %q", out, target)
	}
	remote := gitOutput(t, target, "remote", "get-url", "origin")
	if remote != "git@github-test:tester/project.git" {
		t.Fatalf("origin = %q", remote)
	}
}
