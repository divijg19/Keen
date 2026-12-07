package gid

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/divijg19/Keen/internal/style"
)

// checkIdentity compares the effective author/committer identity with the
// identity resolved from configuration alone.
func (s *session) checkIdentity(label string) int {
	role := strings.ToUpper(label)
	expected, expectedOK := s.cfg.Ident(role, true)
	actual, actualOK := s.cfg.Ident(role, false)

	if actualOK && expectedOK && actual == expected {
		return s.r.result("PASS", label, "Matches configured identity")
	}

	reason := "Resolved identity differs from configuration"
	switch {
	case !expectedOK:
		reason = "No complete configured identity"
	case !actualOK:
		reason = "Git could not resolve a complete identity"
	}
	code := s.r.result("FAIL", label, reason)

	expectedText, actualText := "", ""
	if expectedOK {
		expectedText = expected.String()
	}
	if actualOK {
		actualText = actual.String()
	}
	s.r.fields(20, 8, "Expected", expectedText, "Actual", actualText)
	return code
}

// signingCheck validates the SSH signing configuration and key availability.
// It deliberately does not perform an operational signature test.
func (s *session) signingCheck() int {
	format, err := s.cfg.GetDefault("gpg.format", "openpgp")
	if err != nil {
		format = ""
	}
	auto := "invalid"
	if enabled, err := s.cfg.GetBool("commit.gpgsign", false); err == nil {
		if enabled {
			auto = "true"
		} else {
			auto = "false"
		}
	}
	key, _, _ := s.cfg.GetPath("user.signingKey")
	defaultKey, _, _ := s.cfg.Get("gpg.ssh.defaultKeyCommand")

	var issues []string
	if format != "ssh" {
		issues = append(issues, fmt.Sprintf("Expected gpg.format=ssh; actual: %s.", format))
	}
	if auto != "true" {
		issues = append(issues, fmt.Sprintf("Expected commit.gpgSign=true; actual: %s.", auto))
	}
	if format == "ssh" {
		switch {
		case key == "":
			if defaultKey == "" {
				issues = append(issues, "No SSH signing key is configured.")
			}
		case !strings.HasPrefix(key, "key::") && !strings.HasPrefix(key, "ssh-"):
			path := key
			if !filepath.IsAbs(path) {
				path = filepath.Join(s.root, path)
			}
			if !readableFile(path) {
				issues = append(issues, "Signing key file is missing or unreadable: "+shortPath(key))
			}
		}
	}

	if len(issues) > 0 {
		return s.r.result("FAIL", "Signing", "SSH commit signing is misconfigured", issues...)
	}
	if key == "" {
		return s.r.result("WARN", "Signing", "Signing key is selected by command; key availability was not checked")
	}
	return s.r.result("PASS", "Signing", "SSH signing configured")
}

// readableFile reports whether path is a regular, readable file.
func readableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// check runs every diagnostic in the canonical order and aggregates the
// results. Warnings do not fail the command; any failure does.
func (s *session) check() int {
	s.r.println()

	passed, warnings, failed := 0, 0, 0
	count := func(code int) {
		switch code {
		case 0:
			passed++
		case 3:
			warnings++
		default:
			failed++
		}
	}

	for _, check := range []func() int{
		func() int { return s.checkIdentity("Author") },
		func() int { return s.checkIdentity("Committer") },
		s.signingCheck,
		func() int { return s.remotes("check") },
	} {
		count(check())
	}

	// SSH and GitHub CLI are independent network probes: run them
	// concurrently, but buffer their output so the report keeps its
	// canonical order and the shared renderer is never written from two
	// goroutines.
	sshRenderer, sshOutput := s.r.fork()
	ghRenderer, ghOutput := s.r.fork()
	var wg sync.WaitGroup
	var sshCode, ghCode int
	wg.Add(2)
	go func() { defer wg.Done(); sshCode = s.sshCheckTo(sshRenderer) }()
	go func() { defer wg.Done(); ghCode = s.ghCheckTo(ghRenderer) }()
	wg.Wait()

	s.r.print(sshOutput.String())
	count(sshCode)
	s.r.print(ghOutput.String())
	count(ghCode)

	label := "warnings"
	if warnings == 1 {
		label = "warning"
	}
	colored := func(n int, code string) string {
		return s.r.st.Apply(code, fmt.Sprintf("%d", n))
	}
	s.r.printf("\n  %s passed · %s %s · %s failed\n",
		colored(passed, style.BoldGreen),
		colored(warnings, style.BoldYellow),
		label,
		colored(failed, style.BoldRed))
	s.r.println("  Operational signing not tested.")
	if failed == 0 {
		return 0
	}
	return 1
}
