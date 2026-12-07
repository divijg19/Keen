package gid

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const successBanner = "Hi tester! You've successfully authenticated, but GitHub does not provide shell access.\n"

func TestParseSSHLogin(t *testing.T) {
	cases := []struct {
		name   string
		output string
		exit   int
		want   string
	}{
		{"success exit 0", successBanner, 0, "tester"},
		{"success exit 1", successBanner, 1, "tester"},
		{"warning before banner", "Warning: known host notice\n" + successBanner, 1, "tester"},
		{"hyphenated login", "Hi some-user! You've successfully authenticated, but GitHub does not provide shell access.\n", 1, "some-user"},
		{"transport failure", successBanner, 255, ""},
		{"no banner", "Permission denied (publickey).\n", 1, ""},
		{"missing period", "Hi tester! You've successfully authenticated, but GitHub does not provide shell access\n", 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseSSHLogin(tc.output, tc.exit); got != tc.want {
				t.Errorf("parseSSHLogin = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSSHCheckVerdicts(t *testing.T) {
	cases := []struct {
		name     string
		output   string
		exit     int
		found    bool
		wantCode int
		want     []string
	}{
		{
			name: "authenticated", output: successBanner, exit: 1, found: true,
			wantCode: 0, want: []string{"PASS", "Authenticated as tester"},
		},
		{
			name: "account mismatch", output: "Hi other! You've successfully authenticated, but GitHub does not provide shell access.\n", exit: 1, found: true,
			wantCode: 1, want: []string{"FAIL", "does not match repository identity", "Expected", "tester", "Actual", "other"},
		},
		{
			name: "unconfirmed", output: "Permission denied (publickey).\n", exit: 255, found: true,
			wantCode: 1, want: []string{"FAIL", "could not be confirmed", "SSH exit status: 255"},
		},
		{
			name: "ssh unavailable", found: false,
			wantCode: 1, want: []string{"FAIL", "ssh is unavailable"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gidFixture(t)
			code, out := runGidProbes(t, dir, fakeProbes(tc.output, tc.exit, "tester", tc.found), "ssh")
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d\n%s", code, tc.wantCode, out)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}
}

func TestSSHCheckRejectsAliasThatDoesNotResolveToGitHub(t *testing.T) {
	dir := gidFixture(t)
	p := fakeProbes(successBanner, 1, "tester", true)
	probed := false
	p.sshAuth = func(string) (string, int) {
		probed = true
		return successBanner, 1
	}
	p.sshConfig = func(host, user, port string) (string, error) {
		return "hostname evil.example\n", nil
	}
	code, out := runGidProbes(t, dir, p, "ssh")
	if code != 1 {
		t.Errorf("exit = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "does not resolve to github.com") {
		t.Errorf("output missing alias diagnostic:\n%s", out)
	}
	if probed {
		t.Error("SSH probe must not run when the alias does not resolve to GitHub")
	}
}

func TestSSHWorksOutsideWorkTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	global := "[gid]\n\taccount = tester\n\tsshHost = github.com\n"
	if err := os.WriteFile(filepath.Join(home, "gitconfig"), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()

	code, out := runGidProbes(t, outside, fakeProbes(successBanner, 1, "tester", true), "ssh")
	if code != 0 {
		t.Errorf("gid ssh outside worktree exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "Not inside a Git working tree") {
		t.Errorf("ssh must not require a worktree:\n%s", out)
	}
	if strings.Contains(out, "local ·") {
		t.Errorf("global config must not produce a local-scope advisory:\n%s", out)
	}

	code, out = runGidProbes(t, outside, fakeProbes(successBanner, 1, "tester", true), "remotes")
	if code != 1 || !strings.Contains(out, "Not inside a Git working tree") {
		t.Errorf("gid remotes outside worktree = %d, want 1 with diagnostic\n%s", code, out)
	}
}

func TestCheckReportsLocalIdentityScope(t *testing.T) {
	dir := gidFixture(t) // the fixture configures gid.* in the repository
	code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, "tester", true), "check")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	for _, want := range []string{"gid.account", "gid.sshHost", "local · file:.git/config"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing scope advisory %q:\n%s", want, out)
		}
	}
}

func TestSSHCheckRequiresIdentity(t *testing.T) {
	dir := gidFixture(t)
	gitIn(t, dir, "config", "--unset", "gid.account")
	code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, "tester", true), "ssh")
	if code != 1 || !strings.Contains(out, "Verification requires gid.account and a valid gid.sshHost") {
		t.Errorf("exit = %d, output:\n%s", code, out)
	}
}

func TestGHCheckVerdicts(t *testing.T) {
	cases := []struct {
		name     string
		login    string
		found    bool
		wantCode int
		want     []string
	}{
		{"authenticated", "tester", true, 0, []string{"PASS", "Authenticated as tester"}},
		{"case insensitive", "Tester", true, 0, []string{"PASS", "Authenticated as Tester"}},
		{"mismatch", "other", true, 1, []string{"FAIL", "does not match repository identity", "Expected", "Actual"}},
		{"unconfirmed", "", true, 1, []string{"FAIL", "could not be confirmed"}},
		{"gh unavailable", "tester", false, 1, []string{"FAIL", "gh is unavailable"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := gidFixture(t)
			code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, tc.login, tc.found), "check")
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d\n%s", code, tc.wantCode, out)
			}
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("output missing %q:\n%s", want, out)
				}
			}
		})
	}
}
