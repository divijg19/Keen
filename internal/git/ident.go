package git

import (
	"os"
	"regexp"
	"strings"

	"github.com/divijg19/Keen/internal/env"
)

// Identity is a resolved Git author or committer identity.
type Identity struct {
	Name  string
	Email string
}

// String renders the canonical "Name <email>" form Git reports.
func (i Identity) String() string {
	return i.Name + " <" + i.Email + ">"
}

// Complete reports whether both components resolved.
func (i Identity) Complete() bool {
	return i.Name != "" && i.Email != ""
}

var (
	identLinePattern = regexp.MustCompile(`^(.+ <[^<>]+>) -?[0-9]+ [+-][0-9]{4}$`)
	identNamePattern = regexp.MustCompile(`^(.+) <([^<>]+)>$`)
)

// Ident resolves the effective author or committer identity for role
// ("AUTHOR" or "COMMITTER") through `git var GIT_<role>_IDENT`.
//
// When configured is true, environment identity overrides for that role and
// EMAIL are removed and user.useConfigOnly=true is set, so the result is the
// identity Git would use from configuration alone, without environment or
// machine defaults. This delegates Git's precedence rules to Git; the code
// here never reimplements them.
func (c Config) Ident(role string, configured bool) (Identity, bool) {
	args := make([]string, 0, 5)
	environ := os.Environ()
	if configured {
		args = append(args, "-c", "user.useConfigOnly=true")
		environ = env.Filter(environ,
			"EMAIL",
			"GIT_"+role+"_NAME",
			"GIT_"+role+"_EMAIL",
			"GIT_"+role+"_DATE",
		)
	}
	args = append(args, "var", "GIT_"+role+"_IDENT")
	if c.GitDir != "" {
		args = append([]string{"--git-dir", c.GitDir}, args...)
	}

	res := (Runner{Dir: c.Runner.Dir, Env: environ}).Run(args...)
	if res.ExitCode != 0 || res.Err != nil {
		return Identity{}, false
	}
	line := strings.TrimSpace(res.Stdout)
	if m := identLinePattern.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	parts := identNamePattern.FindStringSubmatch(line)
	if parts == nil {
		return Identity{}, false
	}
	return Identity{Name: parts[1], Email: parts[2]}, true
}
