package git

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Config executes read-only Git configuration queries in a fixed directory.
// All discovery (system/global/local/worktree files, includeIf, environment
// overrides) is delegated to Git; nothing in this package parses config files.
type Config struct {
	Runner Runner
	// GitDir, when set, targets a specific repository's Git directory
	// (`git --git-dir`). It is used before a repository exists (for example,
	// gn reading global identity defaults without inheriting the caller's
	// local config). Empty means Git's normal discovery from Runner.Dir.
	GitDir string
	// Global restricts configuration queries to the global scope
	// (`git config --global`). Include conditions that need a repository are
	// therefore not evaluated, and an enclosing repository's local settings are
	// never inherited. GitDir is ignored when Global is set.
	Global bool
}

// run executes one Git command with the optional GitDir override.
func (c Config) run(args ...string) Result {
	if c.Global {
		if len(args) > 0 && args[0] == "config" {
			// --includes is off by default when a specific file scope is
			// requested; the global identity lives partly in included files.
			args = append([]string{"config", "--global", "--includes"}, args[1:]...)
		}
		return c.Runner.Run(args...)
	}
	if c.GitDir != "" {
		args = append([]string{"--git-dir", c.GitDir}, args...)
	}
	return c.Runner.Run(args...)
}

// Entry is one configuration value together with where Git resolved it from.
// Key is populated by Entries and empty for single-key queries.
type Entry struct {
	Key    string
	Scope  string
	Origin string
	Value  string
}

// Get returns the effective value of key. It reports false when the key is
// unset. Git's --get returns the last value when a key is multivalued; that
// last-wins behavior is part of the contract.
func (c Config) Get(key string) (string, bool, error) {
	res := c.run("config", "--get", key)
	if res.ExitCode == 1 && res.Err != nil {
		return "", false, nil
	}
	if res.ExitCode != 0 || res.Err != nil {
		return "", false, configError(key, res)
	}
	return trimConfigValue(res.Stdout), true, nil
}

// GetDefault returns the effective value of key, or def when it is unset.
func (c Config) GetDefault(key, def string) (string, error) {
	res := c.run("config", "--default", def, "--get", key)
	if res.ExitCode != 0 || res.Err != nil {
		return "", configError(key, res)
	}
	return trimConfigValue(res.Stdout), nil
}

// GetBoolString returns key as Git's canonical boolean string ("true" or
// "false"), or "invalid" when Git rejects the value. Missing keys use def.
// Callers that render the raw state (identity diagnostics) need the three-way
// distinction; GetBool collapses it into an error.
func (c Config) GetBoolString(key string, def bool) string {
	res := c.run("config", "--bool", "--default", strconv.FormatBool(def), "--get", key)
	if res.ExitCode != 0 || res.Err != nil {
		return "invalid"
	}
	return strings.TrimSpace(res.Stdout)
}

// GetBool returns key interpreted as a Git boolean, falling back to def when
// unset. An unparseable value is an error (Git exits non-zero for it).
func (c Config) GetBool(key string, def bool) (bool, error) {
	switch value := c.GetBoolString(key, def); value {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("git config %s: invalid boolean", key)
	}
}

// GetPath returns key expanded as a path (Git expands ~ and normalizes
// separators). It reports false when the key is unset.
func (c Config) GetPath(key string) (string, bool, error) {
	res := c.run("config", "--path", "--get", key)
	if res.ExitCode == 1 && res.Err != nil {
		return "", false, nil
	}
	if res.ExitCode != 0 || res.Err != nil {
		return "", false, configError(key, res)
	}
	return trimConfigValue(res.Stdout), true, nil
}

// GetWithOrigin returns key's effective value with the scope and origin Git
// resolved it from.
func (c Config) GetWithOrigin(key string) (Entry, bool, error) {
	res := c.run("config", "--null", "--show-scope", "--show-origin", "--get", key)
	if res.ExitCode == 1 && res.Err != nil {
		return Entry{}, false, nil
	}
	if res.ExitCode != 0 || res.Err != nil {
		return Entry{}, false, configError(key, res)
	}
	fields := strings.Split(res.Stdout, "\x00")
	if len(fields) < 3 {
		return Entry{}, false, fmt.Errorf("git config %s: unexpected origin output %q", key, res.Stdout)
	}
	// fields is scope, origin, value, "" (values cannot contain NUL).
	return Entry{Scope: fields[0], Origin: fields[1], Value: strings.Join(fields[2:len(fields)-1], "\x00")}, true, nil
}

// Entries returns every configuration entry whose key matches the POSIX
// extended regular expression, in Git's resolution order (system through
// worktree). It is the batched form of GetWithOrigin: one Git process for a
// whole key family instead of one per key.
func (c Config) Entries(pattern string) ([]Entry, error) {
	res := c.run("config", "--null", "--show-scope", "--show-origin", "--get-regexp", pattern)
	if res.ExitCode == 1 && res.Err != nil {
		return nil, nil
	}
	if res.ExitCode != 0 || res.Err != nil {
		return nil, configError(pattern, res)
	}
	fields := strings.Split(res.Stdout, "\x00")
	entries := make([]Entry, 0, len(fields)/3)
	for i := 0; i+2 < len(fields); i += 3 {
		key, value, _ := strings.Cut(fields[i+2], "\n")
		entries = append(entries, Entry{
			Key:    key,
			Scope:  fields[i],
			Origin: fields[i+1],
			Value:  value,
		})
	}
	return entries, nil
}

// EntriesFor returns the effective entries for the exact key names.
func (c Config) EntriesFor(keys []string) ([]Entry, error) {
	quoted := make([]string, len(keys))
	for i, key := range keys {
		quoted[i] = regexp.QuoteMeta(strings.ToLower(key))
	}
	return c.Entries("^(" + strings.Join(quoted, "|") + ")$")
}

func configError(key string, res Result) error {
	detail := strings.TrimSpace(res.Stderr)
	if detail != "" {
		return fmt.Errorf("git config %s: %s", key, detail)
	}
	return fmt.Errorf("git config %s: exit status %d", key, res.ExitCode)
}

// trimConfigValue removes the trailing newline Git appends to config output
// while preserving internal newlines (multiline values).
func trimConfigValue(s string) string {
	return strings.TrimRight(s, "\n")
}
