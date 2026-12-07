package git

import (
	"strconv"
	"strings"
)

// InsideWorkTree reports whether the runner's directory is inside a Git
// working tree (not merely a bare repository).
func (c Config) InsideWorkTree() (bool, error) {
	res := c.Runner.Run("rev-parse", "--is-inside-work-tree")
	if res.ExitCode != 0 || res.Err != nil {
		return false, nil
	}
	return strings.TrimSpace(res.Stdout) == "true", nil
}

// Root returns the absolute top-level directory of the working tree.
func (c Config) Root() (string, error) {
	res := c.Runner.Run("rev-parse", "--show-toplevel")
	if res.ExitCode != 0 || res.Err != nil {
		return "", resultError("git rev-parse --show-toplevel", res)
	}
	return strings.TrimSpace(res.Stdout), nil
}

// Branch returns the current branch name, or "" for a detached HEAD.
func (c Config) Branch() (string, error) {
	res := c.Runner.Run("symbolic-ref", "--quiet", "--short", "HEAD")
	if res.ExitCode == 1 && res.Err != nil {
		return "", nil // detached HEAD: quiet symbolic-ref exits 1
	}
	if res.ExitCode != 0 || res.Err != nil {
		return "", resultError("git symbolic-ref", res)
	}
	return strings.TrimSpace(res.Stdout), nil
}

// Remotes lists configured remote names in Git's order.
func (c Config) Remotes() ([]string, error) {
	res := c.Runner.Run("remote")
	if res.ExitCode != 0 || res.Err != nil {
		return nil, resultError("git remote", res)
	}
	return splitLines(res.Stdout), nil
}

// RemoteURLs returns all fetch URLs (push=false) or push URLs (push=true) for
// one remote.
func (c Config) RemoteURLs(name string, push bool) ([]string, error) {
	args := []string{"remote", "get-url", "--all"}
	if push {
		args = append(args, "--push")
	}
	args = append(args, "--", name)
	res := c.Runner.Run(args...)
	if res.ExitCode != 0 || res.Err != nil {
		return nil, resultError("git remote get-url "+name, res)
	}
	return splitLines(res.Stdout), nil
}

func splitLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func resultError(what string, res Result) error {
	detail := strings.TrimSpace(res.Stderr)
	if detail != "" {
		return &CommandError{Command: what, Detail: detail, ExitCode: res.ExitCode}
	}
	return &CommandError{Command: what, ExitCode: res.ExitCode}
}

// CommandError reports a failed Git command with its exit status and stderr.
type CommandError struct {
	Command  string
	Detail   string
	ExitCode int
}

func (e *CommandError) Error() string {
	if e.Detail != "" {
		return e.Command + ": " + e.Detail
	}
	return e.Command + ": exit status " + strconv.Itoa(e.ExitCode)
}
