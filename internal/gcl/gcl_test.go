package gcl

import (
	"bytes"
	"errors"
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
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q")
	mustGit(t, dir, "config", "gid.sshHost", "github-test")
	return dir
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
		got, ok := normalizeLink(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("normalizeLink(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
		if isLink(tc.in) != tc.ok {
			t.Errorf("isLink(%q) disagrees with normalizeLink", tc.in)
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
			wantCode: 0, wantCalled: true, wantArgs: []string{"--depth", "1", "git@github-test:owner/repo.git"},
		},
		{
			name: "explicit host", args: []string{"-H", "github-work", "owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-work:owner/repo.git"},
		},
		{
			name: "host equals form", args: []string{"--host=github-work", "owner", "repo"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"git@github-work:owner/repo.git"},
		},
		{
			name: "https ignores host", args: []string{"--https", "owner", "repo"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "--unset", "gid.sshHost") },
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "https with clone options", args: []string{"--https", "owner", "repo", "--depth", "1"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"--depth", "1", "https://github.com/owner/repo.git"},
		},
		{
			name: "post-positional flags are clone options", args: []string{"owner", "repo", "--https"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"--https", "git@github-test:owner/repo.git"},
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
			wantCode: 0, wantCalled: true, wantArgs: []string{"--depth", "1", "git@github.com:owner/repo.git"},
		},
		{
			name: "github.com shorthand", args: []string{"github.com/owner/repo.git"},
			wantCode: 0, wantCalled: true, wantArgs: []string{"https://github.com/owner/repo.git"},
		},
		{
			name: "link does not read host config", args: []string{"https://github.com/owner/repo.git"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "--unset", "gid.sshHost") },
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
			name: "no host configured", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "--unset", "gid.sshHost") },
			wantCode: 2, wantErr: "no SSH host configured.",
		},
		{
			name: "identity config unreadable", args: []string{"owner", "repo"},
			mutate: func(t *testing.T, dir string) {
				mustGit(t, dir, "config", "--unset", "gid.sshHost")
				if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte("[gid\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			wantCode: 2, wantErr: "could not read gid.sshHost",
		},
		{
			name: "invalid host", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "gid.sshHost", "-bad") },
			wantCode: 2, wantErr: "invalid SSH host alias: -bad",
		},
		{
			name: "alias does not resolve to github", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "gid.sshHost", "evil") },
			wantCode: 2, wantErr: "does not resolve to GitHub: evil",
		},
		{
			name: "alias cannot be resolved", args: []string{"owner", "repo"},
			mutate:   func(t *testing.T, dir string) { mustGit(t, dir, "config", "gid.sshHost", "broken") },
			wantCode: 2, wantErr: "could not verify SSH host: broken",
		},
		{
			name: "git unavailable", args: []string{"owner", "repo"}, gitMissing: true,
			wantCode: 127, wantErr: "git is required.",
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
