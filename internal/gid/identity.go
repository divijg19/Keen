package gid

import (
	"strings"

	"github.com/divijg19/Keen/internal/git"
)

// identityState is the single verdict shared by the informational and
// diagnostic identity surfaces.
type identityState int

const (
	identityMatch identityState = iota
	identityMismatch
	identityUnresolved
	identityUnconfigured
)

// identityVerdict pairs the effective identity with the identity resolved from
// configuration alone for one Git role.
type identityVerdict struct {
	Label      string
	Actual     git.Identity
	ActualOK   bool
	Expected   git.Identity
	ExpectedOK bool
	State      identityState
}

func (s *session) identityVerdict(role string) identityVerdict {
	v := identityVerdict{
		Label: strings.ToUpper(role[:1]) + strings.ToLower(role[1:]),
	}
	v.Expected, v.ExpectedOK = s.cfg.Ident(role, true)
	v.Actual, v.ActualOK = s.cfg.Ident(role, false)
	switch {
	case !v.ExpectedOK:
		v.State = identityUnconfigured
	case !v.ActualOK:
		v.State = identityUnresolved
	case v.Expected != v.Actual:
		v.State = identityMismatch
	default:
		v.State = identityMatch
	}
	return v
}

// identityVerdicts resolves both roles once so display and check share exactly
// the same evidence.
func (s *session) identityVerdicts() (identityVerdict, identityVerdict) {
	return s.identityVerdict("AUTHOR"), s.identityVerdict("COMMITTER")
}

// infoDescription is the prose form used by the default report.
func (v identityVerdict) infoDescription(shared bool) string {
	description := "Matches configuration"
	switch v.State {
	case identityUnresolved:
		description = "Could not resolve a complete identity"
	case identityUnconfigured:
		description = "No complete configured identity"
	case identityMismatch:
		description = "Differs from configuration; configured: " + v.Expected.String()
	}
	if !shared && v.ActualOK {
		description = v.Actual.String() + " (" + description + ")"
	}
	return description
}

func (s *session) identity() {
	s.r.section("Identity")
	author, committer := s.identityVerdicts()

	var fields []string
	shared := author.ActualOK && committer.ActualOK && author.Actual == committer.Actual
	if shared {
		fields = append(fields, "Name", author.Actual.Name, "Email", author.Actual.Email)
	}
	for _, verdict := range []identityVerdict{author, committer} {
		fields = append(fields, verdict.Label, verdict.infoDescription(shared))
	}
	s.r.fields(2, 12, fields...)
}

// checkIdentity renders one diagnostic verdict (PASS or FAIL with fields).
func (s *session) checkIdentity(v identityVerdict) int {
	if v.State == identityMatch {
		return s.r.result("PASS", v.Label, "Matches configured identity")
	}

	reason := "Resolved identity differs from configuration"
	switch v.State {
	case identityUnconfigured:
		reason = "No complete configured identity"
	case identityUnresolved:
		reason = "Git could not resolve a complete identity"
	}
	code := s.r.result("FAIL", v.Label, reason)

	expected, actual := "", ""
	if v.ExpectedOK {
		expected = v.Expected.String()
	}
	if v.ActualOK {
		actual = v.Actual.String()
	}
	s.r.fields(20, 8, "Expected", expected, "Actual", actual)
	return code
}
