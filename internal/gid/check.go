package gid

import (
	"fmt"
	"sync"

	"github.com/divijg19/Keen/internal/style"
)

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

	author, committer := s.identityVerdicts()
	for _, check := range []func() int{
		func() int { return s.checkIdentity(author) },
		func() int { return s.checkIdentity(committer) },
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
