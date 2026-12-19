package gid

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/divijg19/Keen/internal/env"
	"github.com/divijg19/Keen/internal/pathx"
	"github.com/divijg19/Keen/internal/style"
)

// check runs every diagnostic in the canonical order and aggregates the
// results. Warnings do not fail the command; any failure does. Outside a
// repository the repository checks are skipped with a warning, and --offline
// replaces the SSH and GitHub CLI probes.
func (s *session) check(offline bool) int {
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

	if s.inside {
		author, committer := s.identityVerdicts()
		checks := []func() int{
			func() int { return s.checkIdentity(author) },
			func() int { return s.checkIdentity(committer) },
			s.signingCheck,
		}
		// Path mappings only matter for Git identity when a trigger follows
		// the same tree; validate only when mappings exist.
		if prefixes, err := s.pathMappingPrefixes(); err != nil {
			checks = append(checks, func() int {
				return s.r.result("FAIL", "Path map", "Could not read path mappings")
			})
		} else if len(prefixes) > 0 {
			checks = append(checks, func() int { return s.checkPathMappings(prefixes) })
		}
		checks = append(checks, func() int { return s.remotes("check") })
		for _, check := range checks {
			count(check())
		}
	} else {
		count(s.r.result("WARN", "Git", "Not inside a Git working tree; repository checks skipped"))
	}

	if offline {
		count(s.r.result("WARN", "SSH", "Offline; SSH check skipped"))
		count(s.r.result("WARN", "GitHub CLI", "Offline; GitHub CLI check skipped"))
	} else {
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
	}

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
	if s.inside {
		s.r.println("  Operational signing not tested.")
	}
	if failed == 0 {
		return 0
	}
	return 1
}

// pathMappingPrefixes returns the normalized [gid "path:..."] prefixes.
func (s *session) pathMappingPrefixes() ([]string, error) {
	entries, err := s.cfg.Entries(`^gid\.path:`)
	if err != nil {
		return nil, err
	}
	home := env.Lookup(s.cfg.Runner.Env, "HOME")
	var prefixes []string
	for _, e := range entries {
		if !strings.HasSuffix(e.Key, ".profile") {
			continue
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(e.Key, "gid.path:"), ".profile")
		prefixes = append(prefixes, normalizePathPrefix(raw, home))
	}
	return prefixes, nil
}

// checkPathMappings verifies that Git identity follows the same tree as the
// path map: every mapping prefix must be covered by an includeIf gitdir rule.
func (s *session) checkPathMappings(prefixes []string) int {
	entries, err := s.cfg.Entries(`^includeif\.gitdir`)
	if err != nil {
		return s.r.result("FAIL", "Path map", "Could not read includeIf triggers")
	}
	home := env.Lookup(s.cfg.Runner.Env, "HOME")
	var patterns []string
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.Key), ".path") {
			continue
		}
		i := strings.Index(e.Key, ":")
		if i < 0 {
			continue
		}
		pattern := e.Key[i+1:]
		pattern = pattern[:len(pattern)-len(".path")]
		// Only the static prefix of a glob pattern is provable coverage.
		if j := strings.IndexAny(pattern, "*?["); j >= 0 {
			pattern = pattern[:j]
		}
		pattern = strings.TrimSuffix(pattern, "/")
		if pattern == "" {
			continue
		}
		patterns = append(patterns, normalizePathPrefix(pattern, home))
	}

	var uncovered []string
	for _, prefix := range prefixes {
		covered := false
		for _, pattern := range patterns {
			if prefix == pattern || strings.HasPrefix(prefix, pattern+string(filepath.Separator)) {
				covered = true
				break
			}
		}
		if !covered {
			uncovered = append(uncovered, prefix)
		}
	}
	if len(uncovered) > 0 {
		return s.r.result("WARN", "Path map",
			"Path mappings without a matching includeIf gitdir trigger", uncovered...)
	}
	return s.r.result("PASS", "Path map", "Every path mapping has an includeIf gitdir trigger")
}

// normalizePathPrefix expands ~ and returns an absolute, symlink-resolved path
// when the prefix exists.
func normalizePathPrefix(raw, home string) string {
	p := pathx.ExpandHome(raw, home)
	if resolved, err := pathx.ResolveExisting(p); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}
