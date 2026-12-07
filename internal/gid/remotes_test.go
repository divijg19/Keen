package gid

import (
	"errors"
	"testing"
)

func TestValidateTransport(t *testing.T) {
	resolve := func(host, user, port string) (string, error) {
		switch host {
		case "gitlab.com":
			return "hostname gitlab.com\n", nil
		case "broken":
			return "", errors.New("ssh: not found")
		case "evil", "github-evil":
			return "hostname evil.example\n", nil
		}
		return "hostname github.com\n", nil
	}

	cases := []struct {
		name     string
		url      string
		expected string
		code     int
	}{
		{"configured alias scp", "git@github-test:owner/repo.git", "github-test", 0},
		{"configured alias ssh scheme", "ssh://git@github-test:22/owner/repo.git", "github-test", 0},
		{"configured alias no port", "ssh://git@github-test/owner/repo.git", "github-test", 0},
		{"invalid port", "ssh://git@github-test:abc/owner/repo.git", "github-test", 1},
		{"https github", "https://github.com/owner/repo.git", "github-test", 1},
		{"canonical github not alias", "git@github.com:owner/repo.git", "github-test", 1},
		{"expected alias resolves elsewhere", "git@evil:owner/repo.git", "evil", 1},
		{"github prefix unresolved", "git@github-evil:owner/repo.git", "github-test", 4},
		{"github prefix expected but unresolved", "git@github-evil:owner/repo.git", "github-evil", 1},
		{"github prefix resolved", "git@github-good:owner/repo.git", "github-good", 0},
		{"non github alias ignored", "git@gitlab.com:owner/repo.git", "github-test", 4},
		{"file ignored", "file:///tmp/repo", "github-test", 4},
		{"file uppercase ignored", "FILE:///tmp/repo", "github-test", 4},
		{"https non github ignored", "https://gitlab.com/owner/repo.git", "github-test", 4},
		{"git scheme github", "git://github.com/owner/repo.git", "github-test", 1},
		{"unset expected host", "git@github.com:owner/repo.git", "", 3},
		{"unresolvable alias", "git@broken:owner/repo.git", "github-test", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validateTransport(tc.url, tc.expected, resolve); got.code != tc.code {
				t.Errorf("validateTransport(%q, %q) = %+v, want code %d", tc.url, tc.expected, got, tc.code)
			}
		})
	}
}

func TestValidateTransportPassesUserAndPortToSSH(t *testing.T) {
	var gotHost, gotUser, gotPort string
	resolve := func(host, user, port string) (string, error) {
		gotHost, gotUser, gotPort = host, user, port
		return "hostname github.com\n", nil
	}
	validateTransport("ssh://git@unknown:2222/owner/repo.git", "github-test", resolve)
	if gotHost != "unknown" || gotUser != "git" || gotPort != "2222" {
		t.Errorf("ssh resolver args = %q,%q,%q", gotHost, gotUser, gotPort)
	}
}

func TestValidateTransportSkipsResolverForCanonicalHosts(t *testing.T) {
	calls := 0
	resolve := func(host, user, port string) (string, error) {
		calls++
		return "hostname github.com\n", nil
	}
	validateTransport("git@github.com:owner/repo.git", "github-test", resolve)
	validateTransport("ssh://git@ssh.github.com/owner/repo.git", "github-test", resolve)
	if calls != 0 {
		t.Errorf("resolver called %d times for canonical hosts, want 0", calls)
	}
}

func TestValidateSSHHost(t *testing.T) {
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
		code int
	}{
		{"github.com", 0},
		{"ssh.github.com", 0},
		{"good", 0},
		{"bad", 1},
		{"broken", 1},
	}
	for _, tc := range cases {
		if got := validateSSHHost(tc.host, resolve); got.code != tc.code {
			t.Errorf("validateSSHHost(%q) = %+v, want code %d", tc.host, got, tc.code)
		}
	}
	if calls != 3 {
		t.Errorf("resolver calls = %d, want 3 (canonical hosts skipped)", calls)
	}
}

func TestSSHResolvesToGitHub(t *testing.T) {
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
		if got := sshResolvesToGitHub(config); got != want {
			t.Errorf("sshResolvesToGitHub(%q) = %v, want %v", config, got, want)
		}
	}
}
