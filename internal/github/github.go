// Package github holds the GitHub-specific naming and transport rules shared by
// the gid, gcl, and gn applets. It is deliberately small: it validates GitHub
// identifiers and answers whether an SSH host actually reaches GitHub. It does
// not store credentials or call the GitHub API.
package github

import (
	"os/exec"
	"regexp"
	"strings"
)

var (
	// hostPattern matches an SSH host alias: an alphanumeric first character
	// followed by hostname characters, optionally with a trailing dot handled
	// by NormalizeHost.
	hostPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
	// ownerPattern matches GitHub user and organization logins.
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	// repoPattern is the conservative repository-name grammar used by the
	// original shell tools.
	repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

	sshHostnamePattern = regexp.MustCompile(`(?i)^hostname (github\.com|ssh\.github\.com)\.?$`)
)

// ValidHost reports whether host is a syntactically valid SSH host alias.
func ValidHost(host string) bool {
	return hostPattern.MatchString(host)
}

// ValidOwner reports whether owner is a syntactically valid GitHub login.
func ValidOwner(owner string) bool {
	return ownerPattern.MatchString(owner)
}

// ValidRepo reports whether repo is a syntactically valid repository name.
func ValidRepo(repo string) bool {
	return repoPattern.MatchString(repo)
}

// NormalizeHost lowercases a host and removes a trailing root dot.
func NormalizeHost(host string) string {
	return strings.TrimRight(strings.ToLower(host), ".")
}

// CanonicalHost reports whether host is GitHub's canonical SSH hostname.
func CanonicalHost(host string) bool {
	h := NormalizeHost(host)
	return h == "github.com" || h == "ssh.github.com"
}

// ResolvesToGitHub reports whether resolved OpenSSH configuration points at
// github.com or ssh.github.com.
func ResolvesToGitHub(sshConfig string) bool {
	for _, line := range strings.Split(sshConfig, "\n") {
		if sshHostnamePattern.MatchString(strings.TrimSpace(line)) {
			return true
		}
	}
	return false
}

// ResolveSSH asks OpenSSH to expand host configuration without connecting.
func ResolveSSH(host, user, port string) (string, error) {
	args := []string{"-G", "-o", "CanonicalizeHostname=no"}
	if user != "" {
		args = append(args, "-l", user)
	}
	if port != "" {
		args = append(args, "-p", port)
	}
	args = append(args, "--", host)
	out, err := exec.Command("ssh", args...).Output()
	return string(out), err
}

// VerifySSHHost reports whether host reaches GitHub. Canonical hosts are
// accepted without invoking resolve; every alias is resolved, because a name
// prefix is not evidence of where it points. A resolver error is returned so
// callers can distinguish "cannot verify" from "verified elsewhere".
func VerifySSHHost(host string, resolve func(host, user, port string) (string, error)) (bool, error) {
	h := NormalizeHost(host)
	if CanonicalHost(h) {
		return true, nil
	}
	config, err := resolve(h, "git", "")
	if err != nil {
		return false, err
	}
	return ResolvesToGitHub(config), nil
}

// SSHURL builds the canonical SSH remote URL for a GitHub repository.
func SSHURL(host, owner, repo string) string {
	return "git@" + host + ":" + owner + "/" + repo + ".git"
}

// HTTPSURL builds the canonical HTTPS remote URL for a GitHub repository.
func HTTPSURL(owner, repo string) string {
	return "https://github.com/" + owner + "/" + repo + ".git"
}
