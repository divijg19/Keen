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

	if err := os.WriteFile(filepath.Join(home, "gitconfig"),
		[]byte("[gid \"profile.tester\"]\n\tsshHost = github-test\n[gid]\n\tdefaultProfile = tester\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "config", "user.name", "Test User")
	gitIn(t, dir, "config", "user.email", "test@example.com")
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
		for _, want := range []string{"  GID", "Git and GitHub identity diagnostics.", "gid account", "gid check", "gid ssh", "gid remotes"} {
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
		"Configuration origins",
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

func TestOutsideWorkTree(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := filepath.Join(home, "team", "workspace")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	global := "[gid \"profile.work\"]\n\tsshHost = github-work\n" +
		"[gid \"profile.divijg19\"]\n\tsshHost = github-divijg19\n" +
		"[gid]\n\tdefaultProfile = divijg19\n" +
		"[gid \"path:" + dir + "\"]\n\tprofile = work\n"
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := runGid(t, dir)
	if code != 0 {
		t.Fatalf("gid exit = %d\n%s", code, out)
	}
	for _, want := range []string{
		"  GID\n", "Account", "work", "SSH host", "github-work",
		"Not inside a Git working tree", "path map",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("outside info missing %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "SSH host"); n != 1 {
		t.Errorf("SSH host shown %d times, want 1:\n%s", n, out)
	}

	code, out = runGid(t, dir, "check", "--offline")
	if code != 0 {
		t.Fatalf("gid check --offline exit = %d\n%s", code, out)
	}
	for _, want := range []string{
		"GID · Check", "WARN  Git", "repository checks skipped",
		"Offline; SSH check skipped", "Offline; GitHub CLI check skipped",
		"0 passed · 3 warnings · 0 failed",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("offline check missing %q:\n%s", want, out)
		}
	}

	code, out = runGid(t, dir, "remotes")
	if code != 0 || !strings.Contains(out, "WARN") {
		t.Errorf("remotes outside repo = %d\n%s", code, out)
	}

	banner := "Hi work! You've successfully authenticated, but GitHub does not provide shell access.\n"
	code, out = runGidProbes(t, dir, fakeProbes(banner, 1, "work", true), "ssh")
	if code != 0 || !strings.Contains(out, "Authenticated as work") {
		t.Errorf("ssh outside repo = %d\n%s", code, out)
	}
}

func TestUseMapping(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := filepath.Join(home, "work")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	global := "[include]\n\tpath = ~/.gitconfig-local\n" +
		"[gid \"profile.work\"]\n\tsshHost = github-work\n" +
		"[gid \"profile.divijg19\"]\n\tsshHost = github-divijg19\n" +
		"[gid]\n\tdefaultProfile = divijg19\n"
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(global), 0o644); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(home, ".gitconfig-local")
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	key := "gid.path:" + physical + ".profile"

	code, out := runGid(t, dir, "use", "work")
	if code != 0 || !strings.Contains(out, "Mapped") {
		t.Fatalf("use exit = %d\n%s", code, out)
	}
	if got := gitIn(t, dir, "config", "--file", local, "--get", key); strings.TrimSpace(got) != "work" {
		t.Fatalf("stored profile = %q", got)
	}

	code, out = runGid(t, dir, "use", "--remove")
	if code != 0 || !strings.Contains(out, "Removed") {
		t.Fatalf("use --remove exit = %d\n%s", code, out)
	}
	if strings.Contains(out, "takes precedence") {
		t.Fatalf("post-remove note should be suppressed:\n%s", out)
	}
	if cmd := exec.Command("git", "config", "--file", local, "--get", key); cmd.Run() == nil {
		t.Fatal("mapping still present after --remove")
	}

	code, out = runGid(t, dir, "use", "nobody")
	if code != 1 || !strings.Contains(out, "unknown profile") {
		t.Fatalf("unknown profile = %d\n%s", code, out)
	}
}

func runGidSplit(t *testing.T, dir string, args ...string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := RunIn(dir, args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestAccountMode(t *testing.T) {
	dir := gidFixture(t)

	code, out := runGid(t, dir, "account")
	if code != 0 {
		t.Fatalf("gid account exit = %d\n%s", code, out)
	}
	for _, want := range []string{"GID · Account", "Profile", "tester", "SSH host", "github-test", "GH config", "Source"} {
		if !strings.Contains(out, want) {
			t.Errorf("gid account missing %q:\n%s", want, out)
		}
	}

	code, out, errOut := runGidSplit(t, dir, "account", "--porcelain")
	if code != 0 {
		t.Fatalf("gid account --porcelain exit = %d\n%s", code, errOut)
	}
	fields := strings.Split(strings.TrimSpace(out), "\t")
	if len(fields) != 4 {
		t.Fatalf("porcelain fields = %q", fields)
	}
	if fields[0] != "tester" || fields[1] != "github-test" {
		t.Fatalf("porcelain = %q", fields)
	}
	if want := filepath.Join(os.Getenv("HOME"), ".config", "gh"); fields[2] != want {
		t.Fatalf("gh config dir = %q, want %q", fields[2], want)
	}
	if !strings.Contains(fields[3], "remote origin") {
		t.Fatalf("origin = %q", fields[3])
	}
}

func TestAccountConflictExit(t *testing.T) {
	dir := gidFixture(t)
	global := os.Getenv("GIT_CONFIG_GLOBAL")
	content := "[gid \"profile.tester\"]\n\tsshHost = github-test\n" +
		"[gid \"profile.other\"]\n\tsshHost = github-other\n"
	if err := os.WriteFile(global, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "remote", "add", "upstream", "git@github-other:other/x.git")

	code, out, errOut := runGidSplit(t, dir, "account", "--porcelain")
	if code != 3 {
		t.Fatalf("exit = %d, want 3\nstderr: %s", code, errOut)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("porcelain output on conflict = %q", out)
	}
	if !strings.Contains(errOut, "conflicting GitHub profiles") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestCheckOfflineInRepository(t *testing.T) {
	dir := gidFixture(t)
	// Offline skips the SSH/gh probes; remotes still resolves the alias locally.
	p := fakeProbes(successBanner, 1, "tester", true)
	var out bytes.Buffer
	code := runWithProbes(dir, []string{"check", "--offline"}, &out, &out, p)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, out.String())
	}
	text := out.String()
	for _, want := range []string{
		"4 passed · 2 warnings · 0 failed",
		"Offline; SSH check skipped",
		"Offline; GitHub CLI check skipped",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("offline check missing %q:\n%s", want, text)
		}
	}
}

func TestUseEdges(t *testing.T) {
	dir := gidFixture(t)
	home := os.Getenv("HOME")
	local := filepath.Join(home, ".gitconfig-local")
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}

	code, out := runGid(t, dir, "use", "tester")
	if code != 0 || !strings.Contains(out, "Mapped") {
		t.Fatalf("use tester = %d\n%s", code, out)
	}
	got := gitIn(t, dir, "config", "--file", local, "--get", "gid.path:"+physical+".profile")
	if strings.TrimSpace(got) != "tester" {
		t.Fatalf("stored profile = %q", got)
	}

	// Removing from a file that does not exist is a no-op, not an error.
	missing := filepath.Join(home, "no-such-config")
	code, out = runGid(t, dir, "use", "--remove", "--file", missing)
	if code != 0 || !strings.Contains(out, "No mapping") {
		t.Fatalf("remove missing file = %d\n%s", code, out)
	}

	code, _ = runGid(t, dir, "use", "nobody")
	if code != 1 {
		t.Fatalf("unknown profile exit = %d, want 1", code)
	}
}

func TestCheckPathMappingTrigger(t *testing.T) {
	for _, tc := range []struct {
		name    string
		include bool
		want    string
	}{
		{"covered", true, "PASS  Path map"},
		{"uncovered", false, "WARN  Path map"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := gidFixture(t)
			home := os.Getenv("HOME")
			identityFile := filepath.Join(home, "team-identity")
			if err := os.WriteFile(identityFile, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			content := "[gid \"profile.tester\"]\n\tsshHost = github-test\n" +
				"[gid \"path:" + dir + "\"]\n\tprofile = tester\n"
			if tc.include {
				content += "[includeIf \"gitdir:" + dir + "/\"]\n\tpath = " + identityFile + "\n"
			}
			if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, "tester", true), "check")
			if code != 0 {
				t.Fatalf("exit = %d\n%s", code, out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("output missing %q:\n%s", tc.want, out)
			}
		})
	}
}

// conflictFixture gives the fixture repo two aliased remotes belonging to
// different profiles, the state strict separation refuses.
func conflictFixture(t *testing.T) string {
	t.Helper()
	dir := gidFixture(t)
	global := os.Getenv("GIT_CONFIG_GLOBAL")
	content := "[gid \"profile.tester\"]\n\tsshHost = github-test\n" +
		"[gid \"profile.other\"]\n\tsshHost = github-other\n[gid]\n\tdefaultProfile = tester\n"
	if err := os.WriteFile(global, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "remote", "add", "upstream", "git@github-other:other/x.git")
	return dir
}

func TestRemotesRunsInConflict(t *testing.T) {
	dir := conflictFixture(t)
	code, out := runGidProbes(t, dir, fakeProbes(successBanner, 1, "tester", true), "remotes")
	if code != 1 {
		t.Fatalf("exit = %d, want 1\n%s", code, out)
	}
	for _, want := range []string{"FAIL  Profile", "conflicting GitHub profiles", "github-test", "github-other"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestUseRunsInConflict(t *testing.T) {
	dir := conflictFixture(t)
	physical, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(os.Getenv("HOME"), "repair-local")
	code, out := runGid(t, dir, "use", "--file", local, "tester")
	// The mapping is written; resolution then still reports the conflict.
	if code != 1 {
		t.Fatalf("exit = %d, want 1\n%s", code, out)
	}
	if !strings.Contains(out, "Mapped") {
		t.Errorf("output missing Mapped:\n%s", out)
	}
	got := gitIn(t, dir, "config", "--file", local, "--get", "gid.path:"+physical+".profile")
	if strings.TrimSpace(got) != "tester" {
		t.Fatalf("stored profile = %q", got)
	}
}
