// Package git is Keen's single read-only Git boundary: command execution,
// configuration queries, repository facts, identity resolution, and remote URL
// parsing. Mutating operations (init, remote add, clone) deliberately do not
// live here; they belong to the commands that own them.
package git

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// Result is the complete outcome of one Git invocation. Stdout and Stderr are
// kept separate so callers can parse machine output without diagnostics, and
// ExitCode is preserved because several Git commands use distinct non-zero
// statuses as meaningful outcomes (a missing config key exits 1, an invalid
// bool exits 128, and so on).
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
}

// Runner executes Git in a fixed directory with optional environment and stdin
// overrides. A zero Env inherits the process environment; a non-nil Env is used
// verbatim (matching exec.Cmd semantics).
type Runner struct {
	Dir   string
	Env   []string
	Stdin io.Reader
}

// Run executes `git args...` and captures both streams.
func (r Runner) Run(args ...string) Result {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	if r.Env != nil {
		cmd.Env = r.Env
	}
	if r.Stdin != nil {
		cmd.Stdin = r.Stdin
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	res := Result{
		Stdout: stdout.String(),
		Stderr: stderr.String(),
		Err:    err,
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		res.ExitCode = exitErr.ExitCode()
	} else if err != nil {
		res.ExitCode = -1
	}
	return res
}

// Run is the convenience form used by callers that only need stdout and a
// diagnostic error. On failure the error carries Git's stderr, mirroring
// Keen's original runGit contract.
func Run(dir string, args ...string) (string, error) {
	res := (Runner{Dir: dir}).Run(args...)
	if res.ExitCode != 0 || res.Err != nil {
		cause := res.Err
		if cause == nil {
			cause = fmt.Errorf("git exited with status %d", res.ExitCode)
		}
		if detail := strings.TrimSpace(res.Stderr); detail != "" {
			return res.Stdout, fmt.Errorf("%w: %s", cause, detail)
		}
		return res.Stdout, cause
	}
	return res.Stdout, nil
}
