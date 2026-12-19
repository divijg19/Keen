package gid

import (
	"fmt"
	"strings"

	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/github"
)

// transportIssue is the outcome of the GitHub transport policy. Code 0 passes,
// 1 is a policy violation, 3 is unverifiable, and 4 means the URL is outside
// the policy (non-GitHub, file://) and is ignored.
type transportIssue struct {
	message string
	code    int
}

// validateTransport enforces the GitHub transport policy: a GitHub remote must
// use SSH as git@<resolved SSH host>, and any alias other than the literal
// canonical hosts must actually resolve to github.com or ssh.github.com.
// HTTPS GitHub remotes are policy violations; non-GitHub remotes are outside
// the policy and produce no diagnostic.
func validateTransport(raw, expectedHost string, resolveSSH func(host, user, port string) (string, error)) transportIssue {
	if strings.HasPrefix(strings.ToLower(raw), "file://") {
		return transportIssue{code: 4}
	}
	parsed, ok := git.ParseRemoteURL(raw)
	if !ok || !github.ValidHost(parsed.Host) {
		return transportIssue{code: 4}
	}
	host := github.NormalizeHost(parsed.Host)
	sshTransport := parsed.Transport == "" ||
		parsed.Transport == "ssh" ||
		parsed.Transport == "git+ssh" ||
		parsed.Transport == "ssh+git"

	if host != "github.com" && host != "ssh.github.com" {
		if !sshTransport {
			return transportIssue{code: 4}
		}
		config, err := resolveSSH(host, parsed.User, parsed.Port)
		if err != nil {
			return transportIssue{
				message: fmt.Sprintf("Could not determine whether '%s' is a GitHub SSH alias.", host),
				code:    3,
			}
		}
		if !github.ResolvesToGitHub(config) {
			if host == expectedHost {
				return transportIssue{
					message: fmt.Sprintf("SSH alias '%s' does not resolve to github.com.", host),
					code:    1,
				}
			}
			return transportIssue{code: 4}
		}
	}

	if expectedHost == "" {
		return transportIssue{message: "Cannot validate GitHub transport; no SSH host is resolved.", code: 3}
	}
	if sshTransport && host == expectedHost && parsed.User == "git" {
		if parsed.Port != "" && !numeric(parsed.Port) {
			return transportIssue{message: "Invalid SSH port: " + parsed.Port, code: 1}
		}
		return transportIssue{code: 0}
	}
	return transportIssue{message: "GitHub remote must use SSH as git@" + expectedHost + ".", code: 1}
}

// validateSSHHost verifies that a host used for authentication resolves to
// GitHub before any connection is attempted. The literal canonical hosts need
// no resolution; every alias is checked, including github-* names, because a
// name prefix is not evidence of where it points.
func validateSSHHost(host string, resolveSSH func(host, user, port string) (string, error)) transportIssue {
	h := github.NormalizeHost(host)
	ok, err := github.VerifySSHHost(h, resolveSSH)
	if err != nil {
		return transportIssue{message: fmt.Sprintf("Could not verify SSH host '%s'.", h), code: 1}
	}
	if !ok {
		return transportIssue{message: fmt.Sprintf("SSH host '%s' does not resolve to github.com.", h), code: 1}
	}
	return transportIssue{code: 0}
}

func numeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// remotes implements the info, remotes, and check remote surfaces. The check
// mode is shared with the full check surface in a later release.
func (s *session) remotes(mode string) int {
	switch mode {
	case "info":
		s.r.section("Remotes")
	case "remotes", "list":
		s.r.println()
	}

	remotes, err := s.cfg.Remotes()
	if err != nil {
		return s.r.result("FAIL", "Remotes", "Could not list Git remotes")
	}
	if len(remotes) == 0 {
		return s.r.result("WARN", "Remotes", "No remotes configured")
	}

	var errors, warnings []string
	matched := false
	expectedHost := strings.TrimRight(strings.ToLower(s.sshHost), ".")
	if mode != "info" && s.sshHost != "" && !github.ValidHost(s.sshHost) {
		errors = append(errors, "Invalid SSH host: "+s.sshHost)
	}

	for _, remote := range remotes {
		fetch, fetchErr := s.cfg.RemoteURLs(remote, false)
		if fetchErr != nil {
			errors = append(errors, remote+": Could not resolve fetch URLs.")
		}
		push, pushErr := s.cfg.RemoteURLs(remote, true)
		if pushErr != nil {
			errors = append(errors, remote+": Could not resolve push URLs.")
		}

		directions := []string{"Fetch & push"}
		if strings.Join(fetch, "\n") != strings.Join(push, "\n") {
			directions = []string{"Fetch", "Push"}
		}

		var fields []string
		for _, direction := range directions {
			urls := fetch
			if direction == "Push" {
				urls = push
			}
			for _, url := range urls {
				display := git.RedactURL(url)
				fields = append(fields, direction, display)
				if mode == "info" || mode == "list" {
					continue
				}
				issue := validateTransport(url, expectedHost, s.probes.sshConfig)
				switch issue.code {
				case 0:
					matched = true
				case 1:
					errors = append(errors, fmt.Sprintf("%s (%s): %s Actual: %s", remote, direction, issue.message, display))
				case 3:
					warnings = append(warnings, fmt.Sprintf("%s (%s): %s", remote, direction, issue.message))
				}
			}
		}
		if mode != "check" {
			s.r.printf("    %s\n", remote)
			s.r.fields(6, 12, fields...)
		}
	}

	if mode == "list" {
		return 0
	}
	if mode == "remotes" || (mode == "info" && len(errors) > 0) {
		s.r.println()
	}
	if len(errors) > 0 {
		return s.r.result("FAIL", "Remotes", "Remote transport problems found", append(errors, warnings...)...)
	}
	if len(warnings) > 0 {
		return s.r.result("WARN", "Remotes", "Could not validate every remote", warnings...)
	}
	if mode != "info" {
		if matched {
			return s.r.result("PASS", "Remotes", "All GitHub transport aliases match")
		}
		return s.r.result("PASS", "Remotes", "No GitHub remotes to validate")
	}
	return 0
}
