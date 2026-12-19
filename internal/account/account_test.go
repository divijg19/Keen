package account

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/divijg19/Keen/internal/git"
)

// testEnv isolates resolution from the real user configuration: a temporary
// HOME holds the global config, and Git runs with an explicit environment.
type testEnv struct {
	t    *testing.T
	home string
	env  []string
}

const profileTable = `[gid "profile.divijg19"]
	sshHost = github-divijg19
	ghConfigDir = ~/.config/gh
[gid "profile.work"]
	sshHost = github-work
	ghConfigDir = ~/.config/gh/work
`

func newTestEnv(t *testing.T, global string) *testEnv {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("resolve temp home: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GID_PROFILE", "")
	env := []string{
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"GIT_CONFIG_NOSYSTEM=1",
		"PATH=" + os.Getenv("PATH"),
	}
	if global != "" {
		if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(global), 0o600); err != nil {
			t.Fatalf("write global config: %v", err)
		}
	}
	return &testEnv{t: t, home: home, env: env}
}

func (e *testEnv) dir(rel string) string {
	e.t.Helper()
	dir := filepath.Join(e.home, rel)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatalf("mkdir %s: %v", dir, err)
	}
	return dir
}

func (e *testEnv) resolver(dir string) Resolver {
	return Resolver{Config: git.Config{Runner: git.Runner{Dir: dir, Env: e.env}}}
}

func (e *testEnv) git(dir string, args ...string) {
	e.t.Helper()
	res := (git.Runner{Dir: dir, Env: e.env}).Run(args...)
	if res.ExitCode != 0 || res.Err != nil {
		e.t.Fatalf("git %v: %s", args, res.Stderr)
	}
}

func (e *testEnv) repo(rel string, remotes map[string]string) string {
	e.t.Helper()
	dir := e.dir(rel)
	e.git(dir, "init", "--quiet")
	for name, url := range remotes {
		e.git(dir, "remote", "add", name, url)
	}
	return dir
}

func TestResolvePathMapLongestPrefix(t *testing.T) {
	e := newTestEnv(t, profileTable)
	team := e.dir("work/team")
	vendor := e.dir("work/team/vendor")
	global := fmt.Sprintf(`%s[gid "path:%s"]
	profile = work
[gid "path:%s"]
	profile = divijg19
`, profileTable, team, vendor)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	res, err := e.resolver(e.dir("work/team/project")).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve under team: %v", err)
	}
	if res.Profile != "work" || !strings.Contains(res.Origin, "path map") {
		t.Fatalf("got %+v, want work from path map", res)
	}
	if want := filepath.Join(e.home, ".config/gh/work"); res.GHConfigDir != want {
		t.Fatalf("gh config dir = %q, want %q", res.GHConfigDir, want)
	}

	res, err = e.resolver(e.dir("work/team/vendor/lib")).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve under vendor: %v", err)
	}
	if res.Profile != "divijg19" {
		t.Fatalf("longest prefix profile = %q, want divijg19", res.Profile)
	}
}

func TestResolveRemoteAlias(t *testing.T) {
	e := newTestEnv(t, profileTable)
	repo := e.repo("repo", map[string]string{"origin": "git@github-work:work/app.git"})

	res, err := e.resolver(repo).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" || res.SSHHost != "github-work" {
		t.Fatalf("got %+v, want work/github-work", res)
	}
	if !strings.Contains(res.Origin, "remote origin") {
		t.Fatalf("origin = %q, want remote origin", res.Origin)
	}
}

func TestResolveRemoteOwner(t *testing.T) {
	e := newTestEnv(t, profileTable)
	repo := e.repo("repo", map[string]string{"origin": "https://github.com/work/app.git"})

	res, err := e.resolver(repo).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work", res.Profile)
	}
}

func TestResolveRemoteConflict(t *testing.T) {
	e := newTestEnv(t, profileTable)
	repo := e.repo("repo", map[string]string{
		"origin":   "git@github-work:work/app.git",
		"upstream": "git@github-divijg19:divijg19/app.git",
	})

	_, err := e.resolver(repo).Resolve(Target{})
	if err == nil {
		t.Fatal("expected conflict error")
	}
	for _, want := range []string{"work", "divijg19"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %s", err, want)
		}
	}
}

func TestResolveExplicitTargetWins(t *testing.T) {
	e := newTestEnv(t, profileTable)
	global := fmt.Sprintf("%s[gid \"path:%s\"]\n\tprofile = work\n", profileTable, e.home)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	res, err := e.resolver(e.home).Resolve(Target{Profile: "divijg19"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "divijg19" || !strings.Contains(res.Origin, "target profile") {
		t.Fatalf("got %+v, want divijg19 from target profile", res)
	}
}

func TestResolveEnvironmentWins(t *testing.T) {
	e := newTestEnv(t, profileTable)
	r := e.resolver(e.home)
	// The resolver follows the Git runner's environment, not just the
	// process environment.
	r.Config.Runner.Env = append(r.Config.Runner.Env, "GID_PROFILE=work")

	res, err := r.Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" || !strings.Contains(res.Origin, "GID_PROFILE") {
		t.Fatalf("got %+v, want work from GID_PROFILE", res)
	}
}

func TestResolveOwnerTarget(t *testing.T) {
	e := newTestEnv(t, profileTable)

	res, err := e.resolver(e.home).Resolve(Target{Owner: "work"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" || !strings.Contains(res.Origin, "target owner") {
		t.Fatalf("got %+v, want work from target owner", res)
	}
}

func TestResolveDefaultProfile(t *testing.T) {
	e := newTestEnv(t, profileTable+"[gid]\n\tdefaultProfile = divijg19\n")

	res, err := e.resolver(e.home).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "divijg19" || !strings.Contains(res.Origin, "default profile") {
		t.Fatalf("got %+v, want divijg19 default", res)
	}
}

func TestResolveUnknownProfile(t *testing.T) {
	e := newTestEnv(t, profileTable)
	if _, err := e.resolver(e.home).Resolve(Target{Profile: "nobody"}); err == nil {
		t.Fatal("expected unknown profile error")
	}
}

func TestResolveNonexistentTarget(t *testing.T) {
	e := newTestEnv(t, profileTable)
	team := filepath.Join(e.home, "work", "team")
	global := fmt.Sprintf("%s[gid \"path:%s\"]\n\tprofile = work\n", profileTable, team)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	// Neither the target nor its intermediate directories exist yet.
	res, err := e.resolver(filepath.Join(team, "new", "repo")).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve nonexistent target: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work", res.Profile)
	}
}

func TestResolveTargetConflictsWithPath(t *testing.T) {
	e := newTestEnv(t, profileTable)
	global := fmt.Sprintf("%s[gid \"path:%s\"]\n\tprofile = work\n", profileTable, e.home)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	_, err := e.resolver(e.home).Resolve(Target{Owner: "divijg19"})
	if err == nil {
		t.Fatal("expected conflict between target owner and path map")
	}
	for _, want := range []string{"conflicting", "work", "divijg19"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %s", err, want)
		}
	}
}

func TestOwnerFromURL(t *testing.T) {
	for _, tc := range []struct{ url, want string }{
		{"git@github.com:work/app.git", "work"},
		{"git@github-work:/work/app.git", "work"},
		{"https://github.com/work/app.git", "work"},
		{"ssh://git@github.com/work/app.git", "work"},
		{"ssh://git@github.com:22/work/app.git", "work"},
		{"/home/user/repos/app", ""},
	} {
		if got := ownerFromURL(tc.url); got != tc.want {
			t.Errorf("ownerFromURL(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestResolveDuplicateSSHHost(t *testing.T) {
	e := newTestEnv(t, `[gid "profile.alpha"]
	sshHost = github-shared
[gid "profile.beta"]
	sshHost = github-shared
`)

	_, err := e.resolver(e.home).Resolve(Target{})
	if err == nil || !strings.Contains(err.Error(), "share sshHost") {
		t.Fatalf("err = %v, want duplicate sshHost", err)
	}
}

func TestResolvePathMapLaterEntryWinsTie(t *testing.T) {
	e := newTestEnv(t, profileTable)
	global := fmt.Sprintf("%s[gid \"path:%s\"]\n\tprofile = divijg19\n[gid \"path:%s\"]\n\tprofile = work\n",
		profileTable, e.home, e.home)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := e.resolver(e.home).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want the later entry work", res.Profile)
	}
}

func TestResolvePathMapTilde(t *testing.T) {
	e := newTestEnv(t, profileTable+`[gid "path:~/work/team"]
	profile = work
`)

	res, err := e.resolver(e.dir("work/team/project")).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work", res.Profile)
	}
}

func TestResolveGlobalIgnoresLocal(t *testing.T) {
	e := newTestEnv(t, profileTable+"[gid]\n\tdefaultProfile = divijg19\n")
	repo := e.repo("repo", nil)
	e.git(repo, "config", "gid.defaultProfile", "work")

	r := e.resolver(repo)
	r.Config.Global = true
	res, err := r.Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "divijg19" {
		t.Fatalf("profile = %q, want global divijg19", res.Profile)
	}
}

func TestResolveSymlinkedDirectory(t *testing.T) {
	e := newTestEnv(t, profileTable)
	real := e.dir("real/team")
	link := filepath.Join(e.home, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	global := fmt.Sprintf("%s[gid \"path:%s\"]\n\tprofile = work\n", profileTable, real)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := e.resolver(filepath.Join(link, "project")).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve through symlink: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work", res.Profile)
	}
}

func TestResolveOwnerCaseInsensitive(t *testing.T) {
	e := newTestEnv(t, profileTable)

	res, err := e.resolver(e.home).Resolve(Target{Owner: "WoRk"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work", res.Profile)
	}
}

func TestResolveGlobalFollowsIncludes(t *testing.T) {
	e := newTestEnv(t, "")
	extra := filepath.Join(e.home, "extra.gitconfig")
	if err := os.WriteFile(extra, []byte(profileTable+"[gid]\n\tdefaultProfile = work\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	global := fmt.Sprintf("[include]\n\tpath = %s\n", extra)
	if err := os.WriteFile(filepath.Join(e.home, ".gitconfig"), []byte(global), 0o600); err != nil {
		t.Fatal(err)
	}

	r := e.resolver(e.home)
	r.Config.Global = true
	res, err := r.Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.Profile != "work" {
		t.Fatalf("profile = %q, want work from the included file", res.Profile)
	}
}

func TestResolveGHConfigConvention(t *testing.T) {
	e := newTestEnv(t, `[gid]
	defaultProfile = divijg19
[gid "profile.divijg19"]
	sshHost = github-divijg19
[gid "profile.work"]
	sshHost = github-work
`)
	root := filepath.Join(e.home, ".config", "gh")

	res, err := e.resolver(e.home).Resolve(Target{})
	if err != nil {
		t.Fatalf("resolve default: %v", err)
	}
	if res.GHConfigDir != root {
		t.Fatalf("default gh dir = %q, want %q", res.GHConfigDir, root)
	}

	res, err = e.resolver(e.home).Resolve(Target{Owner: "work"})
	if err != nil {
		t.Fatalf("resolve work: %v", err)
	}
	if want := filepath.Join(root, "work"); res.GHConfigDir != want {
		t.Fatalf("work gh dir = %q, want %q", res.GHConfigDir, want)
	}
}

func TestResolveGHConfigExplicitWins(t *testing.T) {
	e := newTestEnv(t, `[gid "profile.work"]
	sshHost = github-work
	ghConfigDir = ~/custom-gh
`)

	res, err := e.resolver(e.home).Resolve(Target{Owner: "work"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if want := filepath.Join(e.home, "custom-gh"); res.GHConfigDir != want {
		t.Fatalf("gh dir = %q, want explicit %q", res.GHConfigDir, want)
	}
}
