// Package env provides small helpers for manipulating process environment
// slices without depending on the platform.
package env

import "strings"

// Filter returns environ with the named variables removed, preserving order.
func Filter(environ []string, names ...string) []string {
	if len(names) == 0 {
		return environ
	}
	drop := make(map[string]bool, len(names))
	for _, name := range names {
		drop[name] = true
	}
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		name, _, _ := strings.Cut(entry, "=")
		if drop[name] {
			continue
		}
		out = append(out, entry)
	}
	return out
}
