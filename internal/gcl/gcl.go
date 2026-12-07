// Package gcl implements the account-aware GitHub clone workflow. It is a
// mutating command: the clone itself is the only mutation, and it never uses
// the shared read-only Git query boundary.
package gcl

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/github"
)

const usageLine = "Usage: gcl [OPTIONS] <OWNER REPO | LINK> [CLONE_OPTIONS]"

// CloneFunc performs `git clone` with the given arguments in dir. Tests inject
// a fake so no test touches the network; production streams Git's own output.
type CloneFunc func(dir string, args []string, stdout, stderr io.Writer) error

// deps bundles the external capabilities a clone needs.
type deps struct {
	lookPath   func(string) (string, error)
	resolveSSH func(host, user, port string) (string, error)
	clone      CloneFunc
}

func defaultDeps() deps {
	return deps{
		lookPath:   exec.LookPath,
		resolveSSH: github.ResolveSSH,
		clone:      runClone,
	}
}

// Run executes gcl in the current working directory.
func Run(args []string, out, errOut io.Writer) int {
	return RunIn("", args, out, errOut, defaultDeps())
}

// RunIn executes gcl with Git commands rooted at dir and injectable
// dependencies.
func RunIn(dir string, args []string, out, errOut io.Writer, d deps) int {
	opts, err := parseArgs(args)
	switch {
	case errors.Is(err, errHelp):
		printHelp(out)
		return 0
	case errors.Is(err, errUsage):
		writeln(errOut, usageLine)
		writeln(errOut, "Run 'gcl --help' for help.")
		return 2
	case err != nil:
		writeln(errOut, "gcl: "+err.Error())
		return 2
	}

	if _, err := d.lookPath("git"); err != nil {
		writeln(errOut, "gcl: git is required.")
		return 127
	}

	url := opts.Link
	if url == "" {
		host := opts.Host
		if !opts.HTTPS {
			if host == "" {
				cfg := git.Config{Runner: git.Runner{Dir: dir}}
				value, ok, err := cfg.Get("gid.sshHost")
				if err != nil {
					writef(errOut, "gcl: could not read gid.sshHost: %v\n", err)
					return 2
				}
				if ok {
					host = value
				}
			}
			if host == "" {
				writeln(errOut, "gcl: no SSH host configured.")
				writeln(errOut, "Set gid.sshHost or pass --host HOST.")
				return 2
			}
			if !github.ValidHost(host) {
				writef(errOut, "gcl: invalid SSH host alias: %s\n", host)
				return 2
			}
			ok, err := github.VerifySSHHost(host, d.resolveSSH)
			if err != nil {
				writef(errOut, "gcl: could not verify SSH host: %s\n", host)
				return 2
			}
			if !ok {
				writef(errOut, "gcl: SSH host does not resolve to GitHub: %s\n", host)
				return 2
			}
		}

		url = github.HTTPSURL(opts.Owner, opts.Repo)
		if !opts.HTTPS {
			url = github.SSHURL(host, opts.Owner, opts.Repo)
		}
	}
	cloneArgs := append(append([]string{}, opts.CloneOptions...), url)
	if err := d.clone(dir, cloneArgs, out, errOut); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return 1
	}
	return 0
}

type options struct {
	Host  string
	HTTPS bool
	Owner string
	Repo  string
	// Link is a complete clone URL supplied by the user. When set, it is
	// passed to git clone unchanged and host/https options do not apply.
	Link         string
	CloneOptions []string
}

type validationError struct{ msg string }

func (e validationError) Error() string { return e.msg }

var (
	errHelp  = errors.New("help requested")
	errUsage = errors.New("usage")
)

// parseArgs mirrors the shell grammar: options are recognized only before the
// first positional argument (`--stop-nonopt`), and everything after OWNER REPO
// is forwarded to git clone verbatim.
func parseArgs(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("gcl", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var help bool
	fs.StringVar(&o.Host, "H", "", "SSH host alias to use")
	fs.StringVar(&o.Host, "host", "", "SSH host alias to use")
	fs.BoolVar(&o.HTTPS, "https", false, "Clone over HTTPS")
	fs.BoolVar(&help, "h", false, "Show this help")
	fs.BoolVar(&help, "help", false, "Show this help")

	if err := fs.Parse(args); err != nil {
		return o, validationError{err.Error()}
	}
	if help {
		return o, errHelp
	}
	rest := fs.Args()
	if len(rest) < 1 {
		return o, errUsage
	}
	if link, ok := normalizeLink(rest[0]); ok {
		if o.Host != "" || o.HTTPS {
			return o, validationError{"--host and --https apply only to OWNER REPO, not to a clone link"}
		}
		o.Link = link
		o.CloneOptions = rest[1:]
		return o, nil
	}
	if len(rest) < 2 {
		return o, errUsage
	}
	o.Owner, o.Repo, o.CloneOptions = rest[0], rest[1], rest[2:]
	if !github.ValidOwner(o.Owner) {
		return o, validationError{"invalid GitHub owner: " + o.Owner}
	}
	if !github.ValidRepo(o.Repo) {
		return o, validationError{"invalid repository name: " + o.Repo}
	}
	return o, nil
}

// scpLikePattern matches Git's scp-style SSH syntax (user@host:path or
// host:path), which has no scheme separator.
var scpLikePattern = regexp.MustCompile(`^(?:[^@/:]+@)?[^/:]+:.+$`)

// isLink reports whether arg is a complete clone URL rather than an OWNER.
func isLink(arg string) bool {
	_, ok := normalizeLink(arg)
	return ok
}

// normalizeLink returns the clone URL for a link argument. A bare
// github.com/OWNER/REPO address is completed with https://; every other link
// form is returned unchanged. Clone options are never links (they start with
// "-").
func normalizeLink(arg string) (string, bool) {
	if strings.HasPrefix(arg, "-") {
		return "", false
	}
	lower := strings.ToLower(arg)
	if strings.HasPrefix(lower, "github.com/") {
		return "https://" + arg, true
	}
	if strings.HasPrefix(lower, "www.github.com/") {
		return "https://github.com/" + arg[len("www.github.com/"):], true
	}
	if strings.Contains(arg, "://") || scpLikePattern.MatchString(arg) {
		return arg, true
	}
	return "", false
}

// Output helpers discard I/O errors: these streams are the process's own
// stdout/stderr and a closed stream has no recovery.
func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func writeln(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}

func printHelp(out io.Writer) {
	writeln(out, "Usage: gcl [OPTIONS] <OWNER REPO | LINK> [CLONE_OPTIONS]")
	writeln(out)
	writeln(out, "Options:")
	writeln(out, "  -H, --host HOST  SSH host alias to use (OWNER REPO form only)")
	writeln(out, "      --https      Clone over HTTPS (OWNER REPO form only)")
	writeln(out, "  -h, --help       Show this help")
	writeln(out)
	writeln(out, "A LINK (for example https://, ssh://, git://, or git@host:path) is")
	writeln(out, "passed to git clone unchanged.")
	writeln(out)
	writeln(out, "Examples:")
	writeln(out, "  gcl OWNER REPO")
	writeln(out, "  gcl --host github-work OWNER REPO")
	writeln(out, "  gcl --https OWNER REPO")
	writeln(out, "  gcl OWNER REPO --depth 1")
	writeln(out, "  gcl git@github.com:OWNER/REPO.git")
	writeln(out, "  gcl https://github.com/OWNER/REPO.git --depth 1")
}

// runClone is the production clone: Git's stdout/stderr stay attached to the
// caller's streams so progress and prompts behave exactly as `git clone`.
func runClone(dir string, args []string, stdout, stderr io.Writer) error {
	cmd := exec.Command("git", append([]string{"clone"}, args...)...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}
