package gid

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/divijg19/Keen/internal/git"
)

// gidFixture creates an isolated repository with a complete identity
// configuration. It never touches the developer's real Git, SSH, or gh state.
func gidFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("NO_COLOR", "")
	for _, key := range []string{
		"EMAIL",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE",
		"GIT_SSH_COMMAND", "GIT_SSH", "GIT_SSH_VARIANT",
	} {
		old, ok := os.LookupEnv(key)
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if ok {
				_ = os.Setenv(key, old)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "config", "user.name", "Test User")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "gid.account", "tester")
	gitIn(t, dir, "config", "gid.sshHost", "github-test")
	gitIn(t, dir, "config", "gpg.format", "ssh")
	gitIn(t, dir, "config", "commit.gpgsign", "true")
	gitIn(t, dir, "config", "user.signingKey", "~/.ssh/id_test.pub")
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_test.pub"), []byte("ssh-ed25519 AAAA"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "remote", "add", "origin", "git@github-test:owner/repo.git")
	return dir
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func runGid(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := RunIn(dir, args, &out, &out)
	return code, out.String()
}

func runGidProbes(t *testing.T, dir string, p probes, args ...string) (int, string) {
	t.Helper()
	var out bytes.Buffer
	code := runWithProbes(dir, args, &out, &out, p)
	return code, out.String()
}

// fakeProbes supplies deterministic external capabilities. lookPath succeeds
// for every command unless found is false.
func fakeProbes(sshOutput string, sshExit int, ghLogin string, found bool) probes {
	return probes{
		lookPath: func(name string) (string, error) {
			if !found {
				return "", os.ErrNotExist
			}
			return "/usr/bin/" + name, nil
		},
		sshConfig: func(host, user, port string) (string, error) {
			return "hostname github.com\n", nil
		},
		sshAuth: func(string) (string, int) { return sshOutput, sshExit },
		ghLogin: func() (string, error) { return ghLogin, nil },
	}
}

func testSession(t *testing.T, dir string) (*session, *bytes.Buffer) {
	t.Helper()
	buf := new(bytes.Buffer)
	return &session{
		cfg:  git.Config{Runner: git.Runner{Dir: dir}},
		r:    newRenderer(buf),
		root: dir,
	}, buf
}

func TestHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "--help"} {
		code, out := runGid(t, "", arg)
		if code != 0 {
			t.Errorf("gid %s exit = %d, want 0", arg, code)
		}
		for _, want := range []string{"  GID", "Git and GitHub identity diagnostics.", "gid check", "gid ssh", "gid remotes"} {
			if !strings.Contains(out, want) {
				t.Errorf("gid %s output missing %q:\n%s", arg, want, out)
			}
		}
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{"bogus"}, {"check", "extra"}} {
		code, out := runGid(t, "", args...)
		if code != 2 {
			t.Errorf("gid %v exit = %d, want 2", args, code)
		}
		if !strings.Contains(out, "Usage: gid") {
			t.Errorf("gid %v output = %q", args, out)
		}
	}
}

func TestDefaultInfo(t *testing.T) {
	dir := gidFixture(t)
	code, out := runGid(t, dir)
	if code != 0 {
		t.Fatalf("gid exit = %d\n%s", code, out)
	}
	for _, want := range []string{
		"  GID\n",
		"Root", "Branch", "Account", "tester",
		"Identity", "Name", "Test User", "test@example.com",
		"Author", "Committer", "Matches configuration",
		"Signing", "Format", "SSH", "Commits", "Enabled", "~/.ssh/id_test.pub",
		"Authentication", "SSH host", "github-test",
		"Remotes", "origin", "Fetch & push", "git@github-test:owner/repo.git",
		"Configuration origins", "gid.account", "local · .git/config",
		"No author, committer or transport overrides configured.",
		"Configuration only. Run `gid check` for diagnostics.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("default info missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("non-terminal output must not contain ANSI escapes:\n%q", out)
	}
}

func TestDefaultInfoRedactsCredentials(t *testing.T) {
	dir := gidFixture(t)
	gitIn(t, dir, "remote", "set-url", "origin", "https://secret-token@github.com/owner/repo.git")
	code, out := runGid(t, dir)
	if code != 0 {
		t.Fatalf("gid exit = %d\n%s", code, out)
	}
	if strings.Contains(out, "secret-token") {
		t.Errorf("credential leaked into output:\n%s", out)
	}
	if !strings.Contains(out, "https://[redacted]@github.com/owner/repo.git") {
		t.Errorf("redacted URL missing:\n%s", out)
	}
}

func TestRemotesMode(t *testing.T) {
	dir := gidFixture(t)
	p := fakeProbes(successBanner, 1, "tester", true)

	code, out := runGidProbes(t, dir, p, "remotes")
	if code != 0 {
		t.Fatalf("gid remotes exit = %d\n%s", code, out)
	}
	for _, want := range []string{"GID · Remotes", "origin", "git@github-test:owner/repo.git", "PASS", "All GitHub transport aliases match"} {
		if !strings.Contains(out, want) {
			t.Errorf("remotes output missing %q:\n%s", want, out)
		}
	}

	gitIn(t, dir, "remote", "set-url", "origin", "https://github.com/owner/repo.git")
	code, out = runGidProbes(t, dir, p, "remotes")
	if code != 1 {
		t.Errorf("https remote exit = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "Remote transport problems found") {
		t.Errorf("https remote output:\n%s", out)
	}

	gitIn(t, dir, "remote", "remove", "origin")
	code, out = runGidProbes(t, dir, p, "remotes")
	if code != 0 {
		t.Errorf("no remotes exit = %d, want 0 (warning)\n%s", code, out)
	}
	if !strings.Contains(out, "WARN") || !strings.Contains(out, "No remotes configured") {
		t.Errorf("no remotes output:\n%s", out)
	}
}

func TestIdentityMismatchDescription(t *testing.T) {
	dir := gidFixture(t)
	t.Setenv("GIT_AUTHOR_NAME", "Override")
	code, out := runGid(t, dir)
	if code != 0 {
		t.Fatalf("gid exit = %d\n%s", code, out)
	}
	if !strings.Contains(out, "Differs from configuration; configured: Test User <test@example.com>") {
		t.Errorf("mismatch description missing:\n%s", out)
	}
}

func TestNotInWorkTree(t *testing.T) {
	dir := t.TempDir()
	code, out := runGid(t, dir)
	if code != 1 {
		t.Errorf("exit = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "Not inside a Git working tree") {
		t.Errorf("output = %q", out)
	}
}
