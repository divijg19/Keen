package gcl

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gclRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	writeGlobalConfig(t, "[gid \"profile.tester\"]\n\tsshHost = github-test\n[gid]\n\tdefaultProfile = tester\n")
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q")
	return dir
}

func writeGlobalConfig(t *testing.T, content string) {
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

type cloneCall struct {
	called bool
	dir    string
	args   []string
}

func testDeps(call *cloneCall, cloneErr error) deps {
	return deps{
		lookPath: func(string) (string, error) { return "/usr/bin/git", nil },
		resolveSSH: func(host, user, port string) (string, error) {
			switch host {
			case "evil":
				return "hostname evil.example\n", nil
			case "broken":
				return "", errors.New("ssh: not found")
			}
			return "hostname github.com\n", nil
		},
		clone: func(dir string, args []string, stdout, stderr io.Writer) error {
			call.called = true
			call.dir = dir
			call.args = append([]string(nil), args...)
			return cloneErr
		},
	}
}

func TestNormalizeLink(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://github.com/owner/repo.git", "https://github.com/owner/repo.git", true},
		{"ssh://git@github.com/owner/repo.git", "ssh://git@github.com/owner/repo.git", true},
		{"git://github.com/owner/repo.git", "git://github.com/owner/repo.git", true},
		{"file:///tmp/repo", "file:///tmp/repo", true},
		{"git@github.com:owner/repo.git", "git@github.com:owner/repo.git", true},
		{"github.com:owner/repo.git", "github.com:owner/repo.git", true},
		{"github.com/owner/repo.git", "https://github.com/owner/repo.git", true},
		{"www.github.com/owner/repo", "https://github.com/owner/repo", true},
		// The scp-like heuristic also matches a Windows drive path; git
		// itself decides whether it is a URL or a local path.
		{`C:\repo`, `C:\repo`, true},
		{"owner/repo", "", false},
		{"--depth", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeLink(dir, tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("normalizeLink(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNormalizeLinkLocalPaths(t *testing.T) {
	base := t.TempDir()
	for _, d := range []string{"bare", "nested/child"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		in string
		ok bool
	}{
		{filepath.Join(base, "bare"), true},    // absolute existing
		{filepath.Join(base, "missing"), true}, // absolute missing: Git reports it
		{"./missing-repo", true},               // explicit relative syntax
		{"../missing-repo", true},              // explicit relative syntax
		{".", true},                            // explicit path
		{"bare", false},                        // bare existing name stays OWNER-first
		{"nested/child", true},                 // existing path with a separator
		{"nested/missing", false},              // separator but missing and not explicit
		{"owner/repo", false},                  // OWNER-only, not a path
	} {
		if got, ok := normalizeLink(base, tc.in); ok != tc.ok || (ok && got != tc.in) {
			t.Errorf("normalizeLink(%q) = %q, %v; want ok=%v", tc.in, got, ok, tc.ok)
		}
	}
}

func TestRunIn(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		mutate     func(t *testing.T, dir string)
		gitMissing bool
		cloneErr   error
		wantCode   int
		wantArgs   []string
		wantCalled bool
		wantErr    string
		wantOut    string
	}{
		{
			name: "ssh default host", args: []string{"owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "clone options pass through", args: []string{"owner", "repo", "--depth", "1"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git", "--depth", "1"},
		},
		{
			name: "explicit host", args: []string{"-H", "github-test", "owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "host equals form", args: []string{"--host=github-test", "owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "host mismatch refuses", args: []string{"-H", "github-work", "owner", "repo"},
			wantCode: 2, wantErr: "does not belong to profile",
		},
		{
			name: "host with https refuses", args: []string{"--https", "-H", "github-work", "owner", "repo"},
			wantCode: 2, wantErr: "--host applies only to SSH cloning",
		},
		{
			name: "https uses no host", args: []string{"--https", "owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "https with clone options", args: []string{"--https", "owner", "repo", "--depth", "1"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git", "--depth", "1"},
		},
		{
			name: "post-positional flags are clone options", args: []string{"owner", "repo", "--https"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git", "--https"},
		},
		{
			name: "https link passthrough", args: []string{"https://github.com/owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "ssh scp link passthrough", args: []string{"git@github.com:owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github.com:owner/repo.git"},
		},
		{
			name: "ssh scheme link passthrough", args: []string{"ssh://git@github.com/owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"ssh://git@github.com/owner/repo.git"},
		},
		{
			name: "link with clone options", args: []string{"git@github.com:owner/repo.git", "--depth", "1"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github.com:owner/repo.git", "--depth", "1"},
		},
		{
			name: "link with destination", args: []string{"git@github.com:owner/repo.git", "target-dir"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github.com:owner/repo.git", "target-dir"},
		},
		{
			name: "owner repo with destination", args: []string{"owner", "repo", "target-dir"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git", "target-dir"},
		},
		{
			name: "owner/repo shorthand", args: []string{"owner/repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "canonical ssh link warns", args: []string{"git@github.com:owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github.com:owner/repo.git"},
			wantErr: "pushes may use the wrong key",
		},
		{
			name: "github.com shorthand", args: []string{"github.com/owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "link does not read host config", args: []string{"https://github.com/owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "link rejects host option", args: []string{"--host", "github-work", "git@github.com:owner/repo.git"},
			wantCode: 2, wantErr: "apply only to OWNER REPO",
		},
		{
			name: "link rejects https option", args: []string{"--https", "git@github.com:owner/repo.git"},
			wantCode: 2, wantErr: "apply only to OWNER REPO",
		},
		{
			name: "help", args: []string{"--help"},
			wantCode: 0, wantOut: "Usage: gcl",
		},
		{
			name: "missing arguments", args: []string{"owner"},
			wantCode: 2, wantErr: "Usage: gcl",
		},
		{
			name: "invalid owner", args: []string{"bad_owner", "repo"},
			wantCode: 2, wantErr: "invalid GitHub owner: bad_owner",
		},
		{
			name: "invalid repo", args: []string{"owner", "bad name"},
			wantCode: 2, wantErr: "invalid repository name: bad name",
		},
		{
			name: "no profile configured", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { writeGlobalConfig(t, "") },
			wantCode: 2, wantErr: "no GitHub profile configured",
		},
		{
			name: "identity config unreadable", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { writeGlobalConfig(t, "[gid\n") },
			wantCode: 2, wantErr: "could not resolve GitHub profile",
		},
		{
			name: "invalid host", args: []string{"owner", "repo"},
			mutate: func(t *testing.T, dir string) {
				writeGlobalConfig(t, "[gid \"profile.tester\"]\n\tsshHost = -bad\n[gid]\n\tdefaultProfile = tester\n")
			},
			wantCode: 2, wantErr: "invalid SSH host alias: -bad",
		},
		{
			name: "alias does not resolve to github", args: []string{"owner", "repo"},
			mutate: func(t *testing.T, dir string) {
				writeGlobalConfig(t, "[gid \"profile.tester\"]\n\tsshHost = evil\n[gid]\n\tdefaultProfile = tester\n")
			},
			wantCode: 2, wantErr: "does not resolve to GitHub: evil",
		},
		{
			name: "alias cannot be resolved", args: []string{"owner", "repo"},
			mutate: func(t *testing.T, dir string) {
				writeGlobalConfig(t, "[gid \"profile.tester\"]\n\tsshHost = broken\n[gid]\n\tdefaultProfile = tester\n")
			},
			wantCode: 2, wantErr: "could not verify SSH host: broken",
		},
		{
			name: "git unavailable", args: []string{"owner", "repo"}, gitMissing: true,
			wantCode: 127, wantErr: "git is required.",
		},
		{
			name: ".git suffix trimmed", args: []string{"owner", "repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "shorthand .git suffix trimmed", args: []string{"owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
		{
			name: "clone failure", args: []string{"owner", "repo"}, cloneErr: errors.New("boom"),
			wantCode: 1, wantCalled: true, wantArgs: []string{"git@github-test:owner/repo.git"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gclRepo(t)
			if tc.mutate != nil {
				tc.mutate(t, dir)
			}
			call := &cloneCall{}
			d := testDeps(call, tc.cloneErr)
			if tc.gitMissing {
				d.lookPath = func(string) (string, error) { return "", os.ErrNotExist }
			}

			var out, errOut bytes.Buffer
			code := RunIn(dir, tc.args, &out, &errOut, d)
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d (stderr: %s)", code, tc.wantCode, errOut.String())
			}
			if call.called != tc.wantCalled {
				t.Errorf("clone called = %v, want %v", call.called, tc.wantCalled)
			}
			if tc.wantCalled {
				if call.dir != dir {
					t.Errorf("clone dir = %q, want %q", call.dir, dir)
				}
				if strings.Join(call.args, " ") != strings.Join(tc.wantArgs, " ") {
					t.Errorf("clone args = %v, want %v", call.args, tc.wantArgs)
				}
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr missing %q: %s", tc.wantErr, errOut.String())
			}
			if tc.wantOut != "" && !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("stdout missing %q: %s", tc.wantOut, out.String())
			}
		})
	}
}

func TestRunInLocalPathLink(t *testing.T) {
	dir := gclRepo(t)
	source := t.TempDir()
	call := &cloneCall{}
	var out, errOut bytes.Buffer
	code := RunIn(dir, []string{source, "--depth", "1"}, &out, &errOut, testDeps(call, nil))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errOut.String())
	}
	want := []string{source, "--depth", "1"}
	if strings.Join(call.args, " ") != strings.Join(want, " ") {
		t.Fatalf("clone args = %v, want %v", call.args, want)
	}
}

func TestRunInResolvesProfile(t *testing.T) {
	dir := gclRepo(t)
	writeGlobalConfig(t, "[gid \"profile.tester\"]\n\tsshHost = github-test\n"+
		"[gid \"profile.divijg19\"]\n\tsshHost = github-divijg19\n[gid]\n\tdefaultProfile = tester\n")

	call := &cloneCall{}
	var out, errOut bytes.Buffer
	code := RunIn(dir, []string{"divijg19", "repo"}, &out, &errOut, testDeps(call, nil))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %s)", code, errOut.String())
	}
	want := []string{"git@github-divijg19:divijg19/repo.git"}
	if strings.Join(call.args, " ") != strings.Join(want, " ") {
		t.Fatalf("clone args = %v, want %v", call.args, want)
	}
}

func TestRunInRefusesProfileConflict(t *testing.T) {
	dir := gclRepo(t)
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	global := os.Getenv("GIT_CONFIG_GLOBAL")
	content := fmt.Sprintf(`[gid "profile.divijg19"]
	sshHost = github-divijg19
[gid "profile.work"]
	sshHost = github-work
[gid "path:%s"]
	profile = work
`, physical)
	if err := os.WriteFile(global, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	call := &cloneCall{}
	var out, errOut bytes.Buffer
	code := RunIn(dir, []string{"divijg19", "repo"}, &out, &errOut, testDeps(call, nil))
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stderr: %s)", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "conflicting GitHub profiles") {
		t.Fatalf("stderr = %q, want a conflict", errOut.String())
	}
	if call.called {
		t.Fatal("clone ran despite a profile conflict")
	}
}

func TestRunInRealLocalCloneOrder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	base := t.TempDir()
	source := filepath.Join(base, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", source, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	dest := filepath.Join(base, "dest")

	var out, errOut bytes.Buffer
	// Destination and option after the URL: Git's option parser permutes them.
	code := RunIn(base, []string{source, dest, "--quiet"}, &out, &errOut, defaultDeps())
	if code != 0 {
		t.Fatalf("exit = %d\nstderr: %s", code, errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dest, ".git")); err != nil {
		t.Fatalf("destination was not cloned: %v", err)
	}
}
