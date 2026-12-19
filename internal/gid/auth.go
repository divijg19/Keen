package gid

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/divijg19/Keen/internal/github"
)

// sshBannerPattern is GitHub's successful-authentication banner. It is parsed
// line-wise because SSH may emit warnings or host-key notices around it.
var sshBannerPattern = regexp.MustCompile(`(?m)^Hi ([a-zA-Z0-9/-]+)! You've successfully authenticated, but GitHub does not provide shell access\.$`)

// parseSSHLogin extracts the authenticated login from an SSH probe. Only exit
// 0 or 1 can represent GitHub's authentication response; anything else is a
// transport failure and yields no login.
func parseSSHLogin(output string, exitCode int) string {
	if exitCode != 0 && exitCode != 1 {
		return ""
	}
	m := sshBannerPattern.FindStringSubmatch(output)
	if m == nil {
		return ""
	}
	return m[1]
}

// accountResult renders the shared authentication verdict. An empty actual
// login is unconfirmed; a case-insensitive mismatch is a failure with
// Expected/Actual fields; a match passes.
func (s *session) accountResult(r *renderer, service, expected, actual string, details ...string) int {
	if actual == "" {
		return r.result("FAIL", service, "Authentication could not be confirmed", details...)
	}
	if !strings.EqualFold(actual, expected) {
		code := r.result("FAIL", service, "Authentication does not match repository identity")
		r.fields(20, 8, "Expected", expected, "Actual", actual)
		return code
	}
	return r.result("PASS", service, "Authenticated as "+actual)
}

// sshCheck verifies SSH authentication against the configured GitHub alias.
func (s *session) sshCheck() int {
	return s.sshCheckTo(s.r)
}

func (s *session) sshCheckTo(r *renderer) int {
	if s.account == "" || !github.ValidHost(s.sshHost) {
		return r.result("FAIL", "SSH", "Verification requires a resolved account and a valid SSH host")
	}
	if _, err := s.probes.lookPath("ssh"); err != nil {
		return r.result("FAIL", "SSH", "ssh is unavailable")
	}
	if issue := validateSSHHost(s.sshHost, s.probes.sshConfig); issue.code != 0 {
		return r.result("FAIL", "SSH", issue.message)
	}
	output, exitCode := s.probes.sshAuth(s.sshHost)
	login := parseSSHLogin(output, exitCode)
	return s.accountResult(r, "SSH", s.account, login, fmt.Sprintf("SSH exit status: %d", exitCode))
}

// ghCheckTo verifies that the GitHub CLI's active token belongs to
// the resolved account, rendering into r.
func (s *session) ghCheckTo(r *renderer) int {
	if _, err := s.probes.lookPath("gh"); err != nil {
		return r.result("FAIL", "GitHub CLI", "gh is unavailable")
	}
	if s.account == "" {
		return r.result("FAIL", "GitHub CLI", "Verification requires a resolved account")
	}
	login, _ := s.probes.ghLogin()
	return s.accountResult(r, "GitHub CLI", s.account, login)
}
