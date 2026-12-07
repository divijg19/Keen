package gid

import (
	"errors"
	"testing"
)

func TestValidateTransport(t *testing.T) {
	original := sshConfigOutput
	t.Cleanup(func() { sshConfigOutput = original })
	sshConfigOutput = func(host, user, port string) (string, error) {
		switch host {
		case "unknown":
			return "hostname github.com\n", nil
		case "gitlab.com":
			return "hostname gitlab.com\n", nil
		case "broken":
			return "", errors.New("ssh: not found")
		}
		return "hostname " + host + "\n", nil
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
		{"resolved alias still wrong host", "git@unknown:owner/repo.git", "github-test", 1},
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
			if got := validateTransport(tc.url, tc.expected); got.code != tc.code {
				t.Errorf("validateTransport(%q, %q) = %+v, want code %d", tc.url, tc.expected, got, tc.code)
			}
		})
	}
}

func TestValidateTransportPassesUserAndPortToSSH(t *testing.T) {
	original := sshConfigOutput
	t.Cleanup(func() { sshConfigOutput = original })
	var gotHost, gotUser, gotPort string
	sshConfigOutput = func(host, user, port string) (string, error) {
		gotHost, gotUser, gotPort = host, user, port
		return "hostname github.com\n", nil
	}
	validateTransport("ssh://git@unknown:2222/owner/repo.git", "github-test")
	if gotHost != "unknown" || gotUser != "git" || gotPort != "2222" {
		t.Errorf("ssh resolver args = %q,%q,%q", gotHost, gotUser, gotPort)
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
