package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// testRepo creates an isolated Git fixture: a private HOME and global config,
// no system config, no inherited identity environment, and one initialized
// repository. Tests never read or write the developer's real configuration.
func testRepo(t *testing.T) (string, Config) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, "gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	unsetEnv(t,
		"EMAIL",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_AUTHOR_DATE",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_COMMITTER_DATE",
	)
	dir := t.TempDir()
	mustGit(t, dir, "init", "-q")
	mustGit(t, dir, "config", "user.name", "Test User")
	mustGit(t, dir, "config", "user.email", "test@example.com")
	return dir, Config{Runner: Runner{Dir: dir}}
}

func unsetEnv(t *testing.T, keys ...string) {
	t.Helper()
	for _, key := range keys {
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
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

func TestConfigGetLastValueWins(t *testing.T) {
	dir, cfg := testRepo(t)
	mustGit(t, dir, "config", "--add", "test.multi", "one")
	mustGit(t, dir, "config", "--add", "test.multi", "two")

	got, ok, err := cfg.Get("test.multi")
	if err != nil || !ok {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
	if got != "two" {
		t.Errorf("Get = %q, want last value %q", got, "two")
	}
}

func TestConfigGetMissing(t *testing.T) {
	_, cfg := testRepo(t)
	got, ok, err := cfg.Get("test.absent")
	if err != nil || ok || got != "" {
		t.Errorf("Get(missing) = %q, %v, %v; want empty,false,nil", got, ok, err)
	}
}

func TestConfigBool(t *testing.T) {
	dir, cfg := testRepo(t)
	mustGit(t, dir, "config", "test.flag", "yes")
	if got, err := cfg.GetBool("test.flag", false); err != nil || !got {
		t.Errorf("GetBool(yes) = %v, %v", got, err)
	}
	if got, err := cfg.GetBool("test.absent", true); err != nil || !got {
		t.Errorf("GetBool(default) = %v, %v", got, err)
	}
	mustGit(t, dir, "config", "test.flag", "maybe")
	if _, err := cfg.GetBool("test.flag", false); err == nil {
		t.Error("GetBool(invalid) must error")
	}
}

func TestConfigPathExpandsHome(t *testing.T) {
	dir, cfg := testRepo(t)
	home := os.Getenv("HOME")
	mustGit(t, dir, "config", "test.keypath", "~/signing.pub")
	got, ok, err := cfg.GetPath("test.keypath")
	if err != nil || !ok {
		t.Fatalf("GetPath = %q, %v, %v", got, ok, err)
	}
	if want := filepath.Join(home, "signing.pub"); got != want {
		t.Errorf("GetPath = %q, want %q", got, want)
	}
}

func TestConfigWithOrigin(t *testing.T) {
	dir, cfg := testRepo(t)
	mustGit(t, dir, "config", "gid.account", "tester")

	entry, ok, err := cfg.GetWithOrigin("gid.account")
	if err != nil || !ok {
		t.Fatalf("GetWithOrigin = %+v, %v, %v", entry, ok, err)
	}
	if entry.Scope != "local" {
		t.Errorf("Scope = %q, want local", entry.Scope)
	}
	// Git reports the origin relative to the command directory for local
	// config, so the exact string is "file:.git/config" when Dir is the root.
	if entry.Origin != "file:.git/config" {
		t.Errorf("Origin = %q, want file:.git/config", entry.Origin)
	}
	if entry.Value != "tester" {
		t.Errorf("Value = %q, want tester", entry.Value)
	}
}

func TestIdentEffectiveVsConfigured(t *testing.T) {
	_, cfg := testRepo(t)

	configured, ok := cfg.Ident("AUTHOR", true)
	if !ok || configured.Name != "Test User" || configured.Email != "test@example.com" {
		t.Fatalf("configured ident = %+v, %v", configured, ok)
	}

	t.Setenv("GIT_AUTHOR_NAME", "Override")
	t.Setenv("GIT_AUTHOR_EMAIL", "override@example.com")
	effective, ok := cfg.Ident("AUTHOR", false)
	if !ok || effective.Name != "Override" || effective.Email != "override@example.com" {
		t.Fatalf("effective ident = %+v, %v", effective, ok)
	}
	stillConfigured, ok := cfg.Ident("AUTHOR", true)
	if !ok || stillConfigured != configured {
		t.Errorf("configured ident changed with environment: %+v, %v", stillConfigured, ok)
	}
}

func TestRepoFacts(t *testing.T) {
	dir, cfg := testRepo(t)

	inside, err := cfg.InsideWorkTree()
	if err != nil || !inside {
		t.Fatalf("InsideWorkTree = %v, %v", inside, err)
	}
	root, err := cfg.Root()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, _ := filepath.EvalSymlinks(dir); root != resolved && root != dir {
		t.Errorf("Root = %q, want %q", root, dir)
	}
	branch, err := cfg.Branch()
	if err != nil || branch == "" {
		t.Fatalf("Branch = %q, %v", branch, err)
	}

	if remotes, err := cfg.Remotes(); err != nil || len(remotes) != 0 {
		t.Fatalf("Remotes = %v, %v", remotes, err)
	}
	mustGit(t, dir, "remote", "add", "origin", "git@github.com:owner/repo.git")
	remotes, err := cfg.Remotes()
	if err != nil || len(remotes) != 1 || remotes[0] != "origin" {
		t.Fatalf("Remotes = %v, %v", remotes, err)
	}
	urls, err := cfg.RemoteURLs("origin", false)
	if err != nil || len(urls) != 1 || urls[0] != "git@github.com:owner/repo.git" {
		t.Fatalf("RemoteURLs = %v, %v", urls, err)
	}

	mustGit(t, dir, "commit", "-q", "--allow-empty", "-m", "init")
	mustGit(t, dir, "checkout", "-q", "--detach")
	detached, err := cfg.Branch()
	if err != nil || detached != "" {
		t.Errorf("detached Branch = %q, %v; want empty", detached, err)
	}
}

func TestConfigScalarVariants(t *testing.T) {
	dir, cfg := testRepo(t)

	mustGit(t, dir, "config", "test.flag", "maybe")
	if got := cfg.GetBoolString("test.flag", false); got != "invalid" {
		t.Errorf("GetBoolString(invalid) = %q", got)
	}
	if got := cfg.GetBoolString("test.absent", true); got != "true" {
		t.Errorf("GetBoolString(default) = %q", got)
	}
	if got, err := cfg.GetDefault("test.absent", "fallback"); err != nil || got != "fallback" {
		t.Errorf("GetDefault = %q, %v", got, err)
	}
	if _, ok, err := cfg.GetPath("test.absent"); err != nil || ok {
		t.Errorf("GetPath(missing) ok = %v, err = %v", ok, err)
	}

	mustGit(t, dir, "remote", "add", "origin", "git@github.com:owner/repo.git")
	pushURLs, err := cfg.RemoteURLs("origin", true)
	if err != nil || len(pushURLs) != 1 || pushURLs[0] != "git@github.com:owner/repo.git" {
		t.Errorf("RemoteURLs(push) = %v, %v", pushURLs, err)
	}

	outside := Config{Runner: Runner{Dir: t.TempDir()}}
	if inside, err := outside.InsideWorkTree(); err != nil || inside {
		t.Errorf("InsideWorkTree(outside) = %v, %v", inside, err)
	}
}

func TestConfigEntriesFor(t *testing.T) {
	dir, cfg := testRepo(t)
	mustGit(t, dir, "config", "--add", "test.multi", "one")
	mustGit(t, dir, "config", "--add", "test.multi", "two")
	mustGit(t, dir, "config", "test.single", "x")
	mustGit(t, dir, "config", "test.wrapped", "first\nsecond")

	entries, err := cfg.EntriesFor([]string{"test.multi", "test.single", "test.wrapped", "test.absent"})
	if err != nil {
		t.Fatal(err)
	}
	var multi []string
	single := false
	wrapped := ""
	for _, entry := range entries {
		switch entry.Key {
		case "test.multi":
			multi = append(multi, entry.Value)
		case "test.single":
			single = entry.Value == "x" && entry.Scope == "local"
		case "test.wrapped":
			wrapped = entry.Value
		}
	}
	if wrapped != "first\nsecond" {
		t.Errorf("multi-line value = %q, want %q", wrapped, "first\nsecond")
	}
	if len(multi) != 2 || multi[0] != "one" || multi[1] != "two" {
		t.Errorf("multi values = %v, want [one two]", multi)
	}
	if !single {
		t.Errorf("single entry = %+v", entries)
	}

	none, err := cfg.EntriesFor([]string{"absent.one"})
	if err != nil || len(none) != 0 {
		t.Errorf("EntriesFor(absent) = %v, %v", none, err)
	}
}

func TestConfigGitDirTargetsThatRepository(t *testing.T) {
	caller, _ := testRepo(t)
	target, _ := testRepo(t)
	mustGit(t, caller, "config", "gid.account", "caller")
	mustGit(t, target, "config", "gid.account", "target")

	cfg := Config{
		Runner: Runner{Dir: caller},
		GitDir: filepath.Join(target, ".git"),
	}
	got, ok, err := cfg.Get("gid.account")
	if err != nil || !ok {
		t.Fatalf("Get = %q, %v, %v", got, ok, err)
	}
	if got != "target" {
		t.Errorf("Get = %q, want target (caller config must not be inherited)", got)
	}
}

func TestRunCarriesStderr(t *testing.T) {
	dir, _ := testRepo(t)
	_, err := Run(dir, "rev-parse", "--verify", "does-not-exist")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "fatal:") {
		t.Errorf("error should carry git stderr, got %v", err)
	}
}
