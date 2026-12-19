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
	"path/filepath"
	"regexp"
	"strings"

	"github.com/divijg19/Keen/internal/account"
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
	opts, err := parseArgs(dir, args)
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
		// Resolve the tree's profile even for --https: a target that names a
		// different profile than this tree is refused, never silently mixed.
		resolved, resolveErr := account.New(dir).Resolve(account.Target{Owner: opts.Owner})
		host := opts.Host
		var conflict *account.ConflictError
		switch {
		case resolveErr == nil:
			if host == "" {
				host = resolved.SSHHost
			}
		case errors.As(resolveErr, &conflict):
			writef(errOut, "gcl: %v\n", resolveErr)
			return 2
		case errors.Is(resolveErr, account.ErrNoProfile):
			if host == "" {
				writef(errOut, "gcl: %v\n", resolveErr)
				writeln(errOut, "Define [gid \"profile.<login>\"] with sshHost, or pass --host HOST.")
				return 2
			}
		default:
			writef(errOut, "gcl: could not resolve GitHub profile: %v\n", resolveErr)
			return 2
		}
		if !opts.HTTPS {
			if host == "" {
				writef(errOut, "gcl: profile %s has no SSH host.\n", resolved.Profile)
				writeln(errOut, "Set [gid \"profile."+resolved.Profile+"\"] sshHost or pass --host HOST.")
				return 2
			}
			if resolved.SSHHost != "" && !strings.EqualFold(host, resolved.SSHHost) {
				writef(errOut, "gcl: SSH host %s does not belong to profile %s (expected %s).\n",
					host, resolved.Profile, resolved.SSHHost)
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
	if opts.Link != "" {
		warnDirectGitHubSSH(opts.Link, d.resolveSSH, errOut)
	}
	// Git accepts options and an optional destination after the repository
	// URL, so the URL leads and everything else is forwarded verbatim.
	cloneArgs := append([]string{url}, opts.CloneOptions...)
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
func parseArgs(dir string, args []string) (options, error) {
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
	if link, ok := normalizeLink(dir, rest[0]); ok {
		if o.Host != "" || o.HTTPS {
			return o, validationError{"--host and --https apply only to OWNER REPO, not to a clone link"}
		}
		o.Link = link
		o.CloneOptions = rest[1:]
		return o, nil
	}
	if o.HTTPS && o.Host != "" {
		return o, validationError{"--host applies only to SSH cloning"}
	}
	if len(rest) == 1 {
		// OWNER/REPO shorthand: a local path would already have been a link.
		if owner, repo, ok := strings.Cut(rest[0], "/"); ok && !strings.Contains(repo, "/") &&
			github.ValidOwner(owner) {
			canonical, valid := canonicalRepo(repo)
			if !valid {
				return o, validationError{"invalid repository name: " + repo}
			}
			o.Owner, o.Repo = owner, canonical
			return o, nil
		}
	}
	if len(rest) < 2 {
		return o, errUsage
	}
	o.Owner, o.CloneOptions = rest[0], rest[2:]
	if !github.ValidOwner(o.Owner) {
		return o, validationError{"invalid GitHub owner: " + o.Owner}
	}
	repo, valid := canonicalRepo(rest[1])
	if !valid {
		return o, validationError{"invalid repository name: " + rest[1]}
	}
	o.Repo = repo
	return o, nil
}

// canonicalRepo trims the optional .git suffix that clone URLs and copy-pasted
// repository names carry, then validates the result.
func canonicalRepo(repo string) (string, bool) {
	repo = strings.TrimSuffix(repo, ".git")
	return repo, github.ValidRepo(repo)
}

// scpLikePattern matches Git's scp-style SSH syntax (user@host:path or
// host:path), which has no scheme separator.
var scpLikePattern = regexp.MustCompile(`^(?:[^@/:]+@)?[^/:]+:.+$`)

// normalizeLink returns the clone URL for a link argument. A bare
// github.com/OWNER/REPO address is completed with https://; every other link
// form is returned unchanged. Clone options are never links (they start with
// "-").
func normalizeLink(dir, arg string) (string, bool) {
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
	if isLocalPath(dir, arg) {
		return arg, true
	}
	return "", false
}

// isLocalPath reports whether arg is a clone source on the filesystem. An
// existing path is a source only when it is path-like (absolute, dotted, or
// containing a separator), so `gcl OWNER REPO` is never mistaken for a clone
// of a bare ./OWNER directory. Explicit path syntax is forwarded even when
// missing so Git reports the error itself.
func isLocalPath(dir, arg string) bool {
	if arg == "" {
		return false
	}
	if filepath.IsAbs(arg) || arg == "." || arg == ".." ||
		strings.HasPrefix(arg, "."+string(filepath.Separator)) ||
		strings.HasPrefix(arg, ".."+string(filepath.Separator)) {
		return true
	}
	candidate := arg
	if dir != "" {
		candidate = filepath.Join(dir, arg)
	}
	if _, err := os.Stat(candidate); err != nil {
		return false
	}
	return strings.ContainsRune(arg, filepath.Separator)
}

// warnDirectGitHubSSH notes that a canonical github.com SSH link will push
// with whatever default key SSH offers, which may not be the tree's identity.
func warnDirectGitHubSSH(link string, resolve func(host, user, port string) (string, error), errOut io.Writer) {
	u, ok := git.ParseRemoteURL(link)
	if !ok || !github.CanonicalHost(u.Host) {
		return
	}
	if u.Transport != "" && u.Transport != "ssh" && u.Transport != "git+ssh" && u.Transport != "ssh+git" {
		return
	}
	config, err := resolve(u.Host, u.User, u.Port)
	if err != nil {
		return
	}
	for _, line := range strings.Split(config, "\n") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "identityfile ") {
			return
		}
	}
	writef(errOut, "gcl: link targets %s directly and no IdentityFile is configured for it;\n", u.Host)
	writef(errOut, "     pushes may use the wrong key. Consider the OWNER REPO form.\n")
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
	writeln(out, "A LINK (for example https://, ssh://, git://, git@host:path, or")
	writeln(out, "a local path) is passed to git clone unchanged.")
	writeln(out, "Options and an optional destination directory follow the link")
	writeln(out, "and are forwarded to git clone verbatim.")
	writeln(out)
	writeln(out, "Examples:")
	writeln(out, "  gcl OWNER REPO")
	writeln(out, "  gcl OWNER/REPO")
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
