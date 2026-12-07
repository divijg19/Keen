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

	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/github"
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
	target, help, err := parseArgs(args)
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

	resolved, err := resolvePath(base, target)
	if err != nil {
		writef(errOut, "gn: could not resolve path: %v\n", err)
		return 1
	}
	repo := filepath.Base(resolved)

	st := style.For(out)
	est := style.For(errOut)
	fail := func(format string, args ...any) int {
		writef(errOut, "%s %s\n", est.Apply(style.BoldRed, "✗"), fmt.Sprintf(format, args...))
		return 1
	}

	if !github.ValidRepo(repo) {
		writef(errOut, "%s Invalid repository name: %s\n", est.Apply(style.BoldRed, "✗"), repo)
		return 2
	}
	if _, err := os.Stat(filepath.Join(resolved, ".git")); err == nil {
		writef(errOut, "%s Git repository already exists:\n  %s\n", est.Apply(style.BoldRed, "✗"), resolved)
		return 1
	}
	// Read the configured defaults from the target's Git directory (which may
	// not exist yet) without inheriting the caller's repository-local config.
	cfg := git.Config{
		Runner: git.Runner{Dir: base},
		GitDir: filepath.Join(resolved, ".git"),
	}
	account, _, accountErr := cfg.Get("gid.account")
	host, _, hostErr := cfg.Get("gid.sshHost")
	if accountErr != nil || hostErr != nil {
		err := accountErr
		if err == nil {
			err = hostErr
		}
		return fail("Could not read identity configuration: %v", err)
	}
	if account == "" || host == "" {
		return fail("Could not resolve GitHub identity. Set gid.account and gid.sshHost.")
	}
	if !github.ValidOwner(account) || !github.ValidHost(host) {
		return fail("Invalid GitHub account or SSH host.")
	}
	if ok, err := github.VerifySSHHost(host, d.resolveSSH); err != nil {
		return fail("Could not verify SSH host: %s", host)
	} else if !ok {
		return fail("SSH host does not resolve to GitHub: %s", host)
	}

	if entries, err := os.ReadDir(resolved); err == nil && len(entries) > 0 {
		writef(errOut, "gn: %s is not empty; initializing in place.\n", resolved)
	}
	if err := os.MkdirAll(resolved, 0o755); err != nil {
		return fail("Could not create directory:\n  %s", resolved)
	}

	printBanner(out, st, repo)

	if err := d.init(resolved); err != nil {
		return fail("Git initialization failed.")
	}
	remote := github.SSHURL(host, account, repo)
	if err := d.addRemote(resolved, "origin", remote); err != nil {
		writef(errOut, "%s Could not configure origin.\n", est.Apply(style.BoldRed, "✗"))
		writef(errOut, "  Repository initialized at %s\n", resolved)
		return 1
	}

	branch, _ := d.branch(resolved)
	printSummary(out, st, account, resolved, branch, remote)
	return 0
}

func parseArgs(args []string) (string, bool, error) {
	fs := flag.NewFlagSet("gn", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var help bool
	fs.BoolVar(&help, "h", false, "Show this help")
	fs.BoolVar(&help, "help", false, "Show this help")

	if err := fs.Parse(args); err != nil {
		return "", false, err
	}
	if help {
		return "", true, nil
	}
	if fs.NArg() != 1 {
		return "", false, errors.New("expected one directory")
	}
	return fs.Arg(0), false, nil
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
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	existing := abs
	var rest []string
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		rest = append([]string{filepath.Base(existing)}, rest...)
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{resolved}, rest...)...), nil
}

func printHelp(out io.Writer) {
	writeln(out, "Usage: gn <directory>")
	writeln(out)
	writeln(out, "Initialize a Git repository using gid.account and gid.sshHost.")
	writeln(out, "The binary prints the path; a sourced shell shim can change directory.")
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
