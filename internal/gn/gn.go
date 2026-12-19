// Package gn implements Keen's repository initialization workflow: create a
// directory, initialize Git, and configure an SSH origin from the identity
// configured for the invocation context. It is a mutating command, isolated
// here; the shared Git package remains read-only.
package gn

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/divijg19/Keen/internal/account"
	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/github"
	"github.com/divijg19/Keen/internal/pathx"
	"github.com/divijg19/Keen/internal/style"
)

const usageLine = "Usage: gn <directory>"

// deps bundles the external capabilities initialization needs.
type deps struct {
	lookPath   func(string) (string, error)
	resolveSSH func(host, user, port string) (string, error)
	init       func(dir string) error
	addRemote  func(dir, name, url string) error
	branch     func(dir string) (string, error)
}

func defaultDeps() deps {
	return deps{
		lookPath:   exec.LookPath,
		resolveSSH: github.ResolveSSH,
		init: func(dir string) error {
			_, err := git.Run("", "init", "--quiet", dir)
			return err
		},
		addRemote: func(dir, name, url string) error {
			_, err := git.Run(dir, "remote", "add", name, url)
			return err
		},
		branch: func(dir string) (string, error) {
			out, err := git.Run(dir, "branch", "--show-current")
			return strings.TrimSpace(out), err
		},
	}
}

// Run executes gn in the current working directory.
func Run(args []string, out, errOut io.Writer) int {
	return RunIn("", args, out, errOut, defaultDeps())
}

// RunIn executes gn with relative paths resolved against base and injectable
// dependencies.
func RunIn(base string, args []string, out, errOut io.Writer, d deps) int {
	opts, help, err := parseArgs(args)
	if err != nil {
		writeln(errOut, usageLine)
		writeln(errOut, "Run 'gn --help' for help.")
		return 2
	}
	if help {
		printHelp(out)
		return 0
	}
	if _, err := d.lookPath("git"); err != nil {
		writeln(errOut, "gn: git is required.")
		return 127
	}

	resolved, err := resolvePath(base, opts.dir)
	if err != nil {
		writef(errOut, "gn: could not resolve path: %v\n", err)
		return 1
	}
	repo := filepath.Base(resolved)
	// The origin never carries a .git suffix, even when the directory does.
	remoteRepo := strings.TrimSuffix(repo, ".git")

	st := style.For(out)
	est := style.For(errOut)
	fail := func(format string, args ...any) int {
		writef(errOut, "%s %s\n", est.Apply(style.BoldRed, "✗"), fmt.Sprintf(format, args...))
		return 1
	}

	if !github.ValidRepo(remoteRepo) {
		writef(errOut, "%s Invalid repository name: %s\n", est.Apply(style.BoldRed, "✗"), repo)
		return 2
	}
	if _, err := os.Stat(filepath.Join(resolved, ".git")); err == nil {
		writef(errOut, "%s Git repository already exists:\n  %s\n", est.Apply(style.BoldRed, "✗"), resolved)
		return 1
	}
	// Resolve identity in the global scope for the target path: the enclosing
	// repository's local configuration must not leak into the new one, while
	// path mappings and profiles still apply.
	resolver := account.New(resolved)
	resolver.Config.Global = true
	identity, resolveErr := resolver.Resolve(account.Target{Profile: opts.account})
	if resolveErr != nil {
		if errors.Is(resolveErr, account.ErrNoProfile) {
			return fail("Could not resolve GitHub identity. Define [gid \"profile.<login>\"] and gid.defaultProfile.")
		}
		var conflict *account.ConflictError
		if errors.As(resolveErr, &conflict) {
			return fail("Could not resolve GitHub identity: %v", resolveErr)
		}
		return fail("Could not read identity configuration: %v", resolveErr)
	}
	login := identity.Profile
	host := identity.SSHHost
	if opts.host != "" {
		if identity.SSHHost != "" && !strings.EqualFold(opts.host, identity.SSHHost) {
			return fail("SSH host %s does not belong to profile %s (expected %s).",
				opts.host, identity.Profile, identity.SSHHost)
		}
		host = opts.host
	}
	if login == "" || host == "" {
		return fail("Could not resolve GitHub identity. Define [gid \"profile.<login>\"] and gid.defaultProfile.")
	}
	if !github.ValidOwner(login) || !github.ValidHost(host) {
		return fail("Invalid GitHub account or SSH host.")
	}
	if ok, err := github.VerifySSHHost(host, d.resolveSSH); err != nil {
		return fail("Could not verify SSH host: %s", host)
	} else if !ok {
		return fail("SSH host does not resolve to GitHub: %s", host)
	}

	if entries, err := os.ReadDir(resolved); err == nil && len(entries) > 0 && !opts.force {
		return fail("%s is not empty; pass --force to initialize in place.", resolved)
	}
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return fail("Could not create directory:\n  %s", resolved)
	}

	if !opts.printPath {
		printBanner(out, st, repo)
	}

	if err := d.init(resolved); err != nil {
		return fail("Git initialization failed.")
	}
	remote := github.SSHURL(host, login, remoteRepo)
	if err := d.addRemote(resolved, "origin", remote); err != nil {
		writef(errOut, "%s Could not configure origin.\n", est.Apply(style.BoldRed, "✗"))
		writef(errOut, "  Repository initialized at %s\n", resolved)
		return 1
	}

	if opts.printPath {
		writeln(out, resolved)
		return 0
	}
	branch, _ := d.branch(resolved)
	printSummary(out, st, login, resolved, branch, remote)
	return 0
}

// options is gn's parsed command line.
type options struct {
	dir       string
	account   string
	host      string
	force     bool
	printPath bool
}

func parseArgs(args []string) (options, bool, error) {
	var o options
	fs := flag.NewFlagSet("gn", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var help bool
	fs.BoolVar(&help, "h", false, "Show this help")
	fs.BoolVar(&help, "help", false, "Show this help")
	fs.StringVar(&o.account, "account", "", "GitHub account to use")
	fs.StringVar(&o.host, "host", "", "SSH host alias to use")
	fs.BoolVar(&o.force, "force", false, "Initialize a non-empty directory")
	fs.BoolVar(&o.printPath, "print-path", false, "Print only the resolved path")

	if err := fs.Parse(args); err != nil {
		return o, false, err
	}
	if help {
		return o, true, nil
	}
	if fs.NArg() != 1 {
		return o, false, errors.New("expected one directory")
	}
	o.dir = fs.Arg(0)
	return o, false, nil
}

// resolvePath mirrors Fish's `path resolve`: make the path absolute, resolve
// symlinks for the part that exists, and keep the not-yet-created suffix.
func resolvePath(base, p string) (string, error) {
	if !filepath.IsAbs(p) {
		if base == "" {
			base = "."
		}
		p = filepath.Join(base, p)
	}
	return pathx.ResolveExisting(p)
}

func printHelp(out io.Writer) {
	writeln(out, "Usage: gn [OPTIONS] <directory>")
	writeln(out)
	writeln(out, "Initialize a Git repository using the resolved GitHub identity.")
	writeln(out, "The origin is git@SSH_HOST:ACCOUNT/REPOSITORY.git; no identity is")
	writeln(out, "pinned in the new repository.")
	writeln(out)
	writeln(out, "Options:")
	writeln(out, "  --account NAME  GitHub account to use")
	writeln(out, "  --host HOST     SSH host alias to use")
	writeln(out, "  --force         Initialize a non-empty directory")
	writeln(out, "  --print-path    Print only the resolved path")
	writeln(out, "  -h, --help      Show this help")
	writeln(out)
	writeln(out, "Examples:")
	writeln(out, "  gn my-project")
	writeln(out, "  gn ~/Projects/my-project")
	writeln(out, "  gn .")
}

func printBanner(out io.Writer, st style.Style, repo string) {
	writeln(out)
	writeln(out, st.Apply(style.BoldCyan, " gn "))
	writeln(out, st.Apply(style.BrightBlack, strings.Repeat("─", 40)))
	writeln(out, st.Apply(style.BrightBlack, "  Initializing")+" "+repo)
	writeln(out)
}

func printSummary(out io.Writer, st style.Style, account, path, branch, remote string) {
	writeln(out, st.Apply(style.BoldGreen, "✓")+" Git repository initialized")
	writeln(out, st.Apply(style.BoldGreen, "✓")+" SSH remote configured")
	writeln(out)
	writeln(out, st.Apply(style.BoldGreen, " Repository ready "))
	writef(out, "%s  %s%s\n", st.Apply(style.BrightBlack, "  Account "), "  ", st.Apply(style.BoldCyan, account))
	writef(out, "%s  %s%s\n", st.Apply(style.BrightBlack, "  Path    "), "  ", path)
	writef(out, "%s  %s%s\n", st.Apply(style.BrightBlack, "  Branch  "), "  ", branch)
	writef(out, "%s  %s%s\n\n", st.Apply(style.BrightBlack, "  Remote  "), "  ", st.Apply(style.BoldYellow, remote))
}

func writef(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func writeln(w io.Writer, args ...any) {
	_, _ = fmt.Fprintln(w, args...)
}
