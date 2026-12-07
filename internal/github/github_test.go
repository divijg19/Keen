package github

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidators(t *testing.T) {
	hosts := map[string]bool{
		"github-divijg19": true,
		"github.com":      true,
		"-bad":            false,
		".bad":            false,
		"":                false,
		"host with space": false,
	}
	for host, want := range hosts {
		if got := ValidHost(host); got != want {
			t.Errorf("ValidHost(%q) = %v, want %v", host, got, want)
		}
	}

	owners := map[string]bool{
		"divijg19":    true,
		"some-org":    true,
		"-bad":        false,
		"under_score": false,
		"":            false,
	}
	for owner, want := range owners {
		if got := ValidOwner(owner); got != want {
			t.Errorf("ValidOwner(%q) = %v, want %v", owner, got, want)
		}
	}

	repos := map[string]bool{
		"Keen":      true,
		"my.repo-2": true,
		".hidden":   true,
		"bad name":  false,
		"":          false,
	}
	for repo, want := range repos {
		if got := ValidRepo(repo); got != want {
			t.Errorf("ValidRepo(%q) = %v, want %v", repo, got, want)
		}
	}
}

func TestNormalizeAndCanonicalHost(t *testing.T) {
	if got := NormalizeHost("GitHub.COM."); got != "github.com" {
		t.Errorf("NormalizeHost = %q", got)
	}
	for host, want := range map[string]bool{
		"github.com":      true,
		"ssh.github.com.": true,
		"github-alias":    false,
		"":                false,
	} {
		if got := CanonicalHost(host); got != want {
			t.Errorf("CanonicalHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestResolvesToGitHub(t *testing.T) {
	cases := map[string]bool{
		"hostname github.com\n":                    true,
		"hostname ssh.github.com\n":                true,
		"hostname github.com.\n":                   true,
		"Hostname GitHub.com\n":                    true,
		"hostname gitlab.com\n":                    false,
		"user git\nhostname github.com\nport 22\n": true,
		"": false,
	}
	for config, want := range cases {
		if got := ResolvesToGitHub(config); got != want {
			t.Errorf("ResolvesToGitHub(%q) = %v, want %v", config, got, want)
		}
	}
}

func TestResolveSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture is Unix-only")
	}
	bin := t.TempDir()
	argsFile := filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$SSH_ARGS_FILE\"\necho 'hostname github.com'\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("SSH_ARGS_FILE", argsFile)

	out, err := ResolveSSH("alias", "git", "2222")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "hostname github.com") {
		t.Errorf("output = %q", out)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"-G\n", "CanonicalizeHostname=no\n", "-l\ngit\n", "-p\n2222\n", "--\nalias\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("ssh args missing %q:\n%s", want, args)
		}
	}
}

func TestVerifySSHHost(t *testing.T) {
	calls := 0
	resolve := func(host, user, port string) (string, error) {
		calls++
		switch host {
		case "good":
			return "hostname github.com\n", nil
		case "bad":
			return "hostname evil.example\n", nil
		}
		return "", errors.New("ssh: not found")
	}

	cases := []struct {
		host string
		ok   bool
		err  bool
	}{
		{"github.com", true, false},
		{"ssh.github.com", true, false},
		{"good", true, false},
		{"bad", false, false},
		{"broken", false, true},
	}
	for _, tc := range cases {
		ok, err := VerifySSHHost(tc.host, resolve)
		if ok != tc.ok || (err != nil) != tc.err {
			t.Errorf("VerifySSHHost(%q) = %v, %v; want %v, err=%v", tc.host, ok, err, tc.ok, tc.err)
		}
	}
	if calls != 3 {
		t.Errorf("resolver calls = %d, want 3 (canonical hosts skipped)", calls)
	}
}

func TestURLs(t *testing.T) {
	if got := SSHURL("github-work", "org", "repo"); got != "git@github-work:org/repo.git" {
		t.Errorf("SSHURL = %q", got)
	}
	if got := HTTPSURL("org", "repo"); got != "https://github.com/org/repo.git" {
		t.Errorf("HTTPSURL = %q", got)
	}
}
