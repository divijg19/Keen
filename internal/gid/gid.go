package gid

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/divijg19/Keen/internal/account"
	"github.com/divijg19/Keen/internal/git"
)

const usageLine = "Usage: gid [check [--offline]|ssh|remotes|use [--file FILE] [--remove] [PROFILE]|help]"

// invocation is gid's parsed command line.
type invocation struct {
	mode      string
	profile   string
	file      string
	remove    bool
	offline   bool
	porcelain bool
	help      bool
	target    account.Target
}

// parseInvocation accepts the mode words plus `use`'s small option set. Every
// mode is strict about extra arguments so typos are usage errors.
func parseInvocation(args []string) (invocation, bool) {
	var inv invocation
	if len(args) == 0 {
		return inv, true
	}
	switch args[0] {
	case "check":
		inv.mode = "check"
		for _, a := range args[1:] {
			if a != "--offline" {
				return inv, false
			}
			inv.offline = true
		}
	case "ssh", "remotes", "help", "-h", "--help":
		if len(args) > 1 {
			return inv, false
		}
		inv.mode = args[0]
	case "account":
		inv.mode = "account"
		for i := 1; i < len(args); i++ {
			switch a := args[i]; {
			case a == "--porcelain":
				inv.porcelain = true
			case a == "-h" || a == "--help":
				inv.help = true
			case a == "--profile", a == "--owner", a == "--url":
				if i+1 >= len(args) {
					return inv, false
				}
				i++
				setTarget(&inv.target, a, args[i])
			case strings.HasPrefix(a, "--profile="),
				strings.HasPrefix(a, "--owner="),
				strings.HasPrefix(a, "--url="):
				flag, value, _ := strings.Cut(a, "=")
				setTarget(&inv.target, flag, value)
			default:
				return inv, false
			}
		}
	case "use":
		inv.mode = "use"
		for i := 1; i < len(args); i++ {
			switch a := args[i]; {
			case a == "--remove":
				inv.remove = true
			case a == "-h" || a == "--help":
				inv.help = true
			case a == "--file":
				if i+1 >= len(args) {
					return inv, false
				}
				i++
				inv.file = args[i]
			case strings.HasPrefix(a, "-"):
				return inv, false
			case inv.profile == "":
				inv.profile = a
			default:
				return inv, false
			}
		}
		if !inv.help && inv.remove == (inv.profile != "") {
			return inv, false // exactly one of --remove or PROFILE
		}
	default:
		return inv, false
	}
	return inv, true
}

func setTarget(t *account.Target, flag, value string) {
	switch flag {
	case "--profile":
		t.Profile = value
	case "--owner":
		t.Owner = value
	case "--url":
		t.URL = value
	}
}

// Run executes gid in the current working directory.
func Run(args []string, out, errOut io.Writer) int {
	return RunIn("", args, out, errOut)
}

// RunIn executes gid with Git commands rooted at dir ("" means the process
// working directory), writing the report to out. The directory parameter exists
// so tests can operate on isolated fixtures without changing the process
// working directory.
func RunIn(dir string, args []string, out, errOut io.Writer) int {
	return runWithProbes(dir, args, out, errOut, defaultProbes())
}

// runWithProbes is RunIn with injectable external capabilities. Tests use it so
// authentication checks never invoke ssh, gh, or the network.
func runWithProbes(dir string, args []string, out, errOut io.Writer, p probes) int {
	inv, ok := parseInvocation(args)
	if !ok {
		_, _ = fmt.Fprintln(errOut, usageLine)
		_, _ = fmt.Fprintln(errOut, "Run 'gid --help' for help.")
		return 2
	}
	r := newRenderer(out)
	if inv.mode == "help" || inv.mode == "-h" || inv.mode == "--help" {
		printHelp(r)
		return 0
	}
	if inv.help {
		printSubHelp(r, inv.mode)
		return 0
	}
	if _, err := exec.LookPath("git"); err != nil {
		return r.result("FAIL", "Git", "git is unavailable")
	}
	if inv.mode == "account" {
		return runAccount(dir, inv, out, errOut)
	}
	cfg := git.Config{Runner: git.Runner{Dir: dir}}
	// use only writes configuration, so it must run even when the current
	// identity is in a conflicting state it is meant to repair.
	if inv.mode == "use" {
		s := &session{cfg: cfg, r: r, probes: p}
		return s.runUse(inv)
	}
	inside, _ := cfg.InsideWorkTree()
	root, branch := "", ""
	if inside {
		var err error
		root, err = cfg.Root()
		if err != nil {
			return r.result("FAIL", "Git", "Could not resolve the repository root")
		}
		branch, _ = cfg.Branch()
	}

	login, sshHost, origin, ghConfigDir, conflict := "", "", "", "", ""
	resolution, resolveErr := account.New(dir).Resolve(account.Target{})
	switch {
	case resolveErr == nil:
		login, sshHost = resolution.Profile, resolution.SSHHost
		origin, ghConfigDir = resolution.Origin, resolution.GHConfigDir
	case errors.Is(resolveErr, account.ErrNoProfile):
		origin = "no GitHub profile configured"
	default:
		var conflictErr *account.ConflictError
		if !errors.As(resolveErr, &conflictErr) {
			return r.result("FAIL", "Profile", resolveErr.Error())
		}
		// Informational surfaces still work in a conflict; they show it.
		conflict = conflictErr.Error()
		origin = "conflicting GitHub profiles"
	}

	s := &session{
		cfg:         cfg,
		r:           r,
		probes:      p,
		root:        root,
		branch:      branch,
		inside:      inside,
		account:     login,
		sshHost:     sshHost,
		origin:      origin,
		ghConfigDir: ghConfigDir,
		conflict:    conflict,
	}

	switch inv.mode {
	case "ssh":
		return s.runSSH()
	case "remotes":
		return s.runRemotes()
	case "check":
		return s.runCheck(inv.offline)
	default:
		if !inside {
			return s.runOutside()
		}
		return s.runInfo()
	}
}

func (s *session) runSSH() int {
	s.r.heading("GID · SSH")
	if s.conflict != "" {
		return s.r.result("FAIL", "Profile", s.conflict)
	}
	s.r.fields(2, 12, "SSH host", s.sshHost, "Expected", s.account)
	s.r.println()
	return s.sshCheck()
}

func (s *session) runRemotes() int {
	s.r.heading("GID · Remotes")
	if !s.inside {
		s.r.println()
		s.r.result("WARN", "Remotes", "Not inside a Git working tree")
		return 0
	}
	if s.conflict != "" {
		s.r.println()
		s.r.result("FAIL", "Profile", s.conflict)
		s.remotes("list")
		return 1
	}
	if s.remotes("remotes") == 1 {
		return 1
	}
	return 0
}

func (s *session) runCheck(offline bool) int {
	s.r.heading("GID · Check")
	if s.conflict != "" {
		return s.r.result("FAIL", "Profile", s.conflict)
	}
	fields := []string{"Account", displayValue(s.account)}
	if s.inside {
		fields = append([]string{"Repository", filepath.Base(s.root)}, fields...)
	}
	if s.origin != "" {
		fields = append(fields, "Source", displayOrigin(s.origin))
	}
	s.r.fields(2, 12, fields...)
	return s.check(offline)
}

// runOutside renders what is meaningful outside a repository: the resolved
// account, its transport, and where it came from.
func (s *session) runOutside() int {
	s.r.heading("GID")
	if s.conflict != "" {
		s.r.result("FAIL", "Profile", s.conflict)
	}
	fields := []string{"Account", displayValue(s.account)}
	if s.origin != "" {
		fields = append(fields, "Source", displayOrigin(s.origin))
	}
	if s.ghConfigDir != "" {
		fields = append(fields, "GH config", shortPath(s.ghConfigDir))
	}
	s.r.fields(2, 12, fields...)
	s.noProfileHint()
	s.r.section("Authentication")
	s.r.fields(2, 12, "SSH host", displayValue(s.sshHost))
	s.r.println()
	s.r.println("  Not inside a Git working tree; configuration only. Run `gid check` for diagnostics.")
	return 0
}

func (s *session) runInfo() int {
	s.r.heading("GID")
	if s.conflict != "" {
		s.r.result("FAIL", "Profile", s.conflict)
	}
	fields := []string{
		"Root", shortPath(s.root),
		"Branch", branchLabel(s.branch),
		"Account", displayValue(s.account),
	}
	if s.origin != "" {
		fields = append(fields, "Source", displayOrigin(s.origin))
	}
	s.r.fields(2, 12, fields...)
	s.noProfileHint()
	s.identity()
	s.signingInfo()
	s.r.section("Authentication")
	authFields := []string{"SSH host", displayValue(s.sshHost)}
	if s.ghConfigDir != "" {
		authFields = append(authFields, "GH config", shortPath(s.ghConfigDir))
	}
	s.r.fields(2, 12, authFields...)
	remoteStatus := s.remotes("info")
	s.origins()
	s.r.println()
	s.r.println("  Configuration only. Run `gid check` for diagnostics.")
	if remoteStatus == 1 {
		return 1
	}
	return 0
}

func branchLabel(branch string) string {
	if branch == "" {
		return "detached"
	}
	return branch
}

// displayValue keeps an empty identity visible instead of rendering a blank
// column.
func displayValue(value string) string {
	if value == "" {
		return "(none)"
	}
	return value
}

// noProfileHint tells the user what to configure when nothing resolved.
func (s *session) noProfileHint() {
	if s.account != "" || s.conflict != "" {
		return
	}
	s.r.println("  Define [gid \"profile.<login>\"] and gid.defaultProfile.")
}

// displayOrigin shortens resolver origins for humans: file: prefixes are
// dropped and the home directory becomes ~. Machine output keeps the raw form.
func displayOrigin(origin string) string {
	origin = strings.ReplaceAll(origin, "file:", "")
	if home := os.Getenv("HOME"); home != "" {
		origin = strings.ReplaceAll(origin, home, "~")
	}
	return origin
}

type session struct {
	cfg         git.Config
	r           *renderer
	probes      probes
	root        string
	branch      string
	inside      bool
	account     string
	sshHost     string
	origin      string
	ghConfigDir string
	conflict    string
}

func (s *session) origins() {
	s.r.section("Configuration origins")

	keys := []string{
		"user.name", "user.email", "user.useConfigOnly", "user.signingKey",
		"commit.gpgSign", "gpg.format", "gpg.ssh.program", "gpg.ssh.defaultKeyCommand",
		"gpg.ssh.allowedSignersFile",
		"author.name", "author.email", "committer.name", "committer.email",
		"core.sshCommand", "ssh.variant",
	}
	overrides := map[string]bool{
		"author.name": true, "author.email": true,
		"committer.name": true, "committer.email": true,
		"core.sshCommand": true, "ssh.variant": true,
	}

	// One Git process resolves every origin; Git returns entries in
	// resolution order, so the last value per key is the effective one.
	entries, entriesErr := s.cfg.EntriesFor(keys)
	last := make(map[string]git.Entry, len(entries))
	for _, entry := range entries {
		last[strings.ToLower(entry.Key)] = entry
	}

	var sources []string
	groups := make(map[string][]string)
	hasOverrides := false
	for _, key := range keys {
		entry, ok := last[strings.ToLower(key)]
		if !ok {
			continue
		}
		if overrides[key] {
			hasOverrides = true
		}
		origin := entry.Origin
		if strings.HasPrefix(origin, "file:") {
			origin = shortPath(strings.TrimPrefix(origin, "file:"))
		}
		source := entry.Scope + " · " + origin
		if _, exists := groups[source]; !exists {
			sources = append(sources, source)
		}
		groups[source] = append(groups[source], key)
	}

	for _, source := range sources {
		s.r.print("    ")
		s.r.value(4, source)
		for _, key := range groups[source] {
			s.r.printf("      %s\n", key)
		}
	}
	if entriesErr != nil {
		s.r.printf("  Could not read configuration origins: %v\n", entriesErr)
	} else if len(sources) == 0 {
		s.r.println("  No identity settings configured.")
	}

	var environment []string
	for _, key := range []string{
		"GID_PROFILE",
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL",
		"GIT_SSH_COMMAND", "GIT_SSH", "GIT_SSH_VARIANT",
	} {
		if _, ok := os.LookupEnv(key); ok {
			environment = append(environment, key)
		}
	}
	if len(environment) > 0 {
		s.r.println()
		s.r.printf("  Environment overrides: %s\n", strings.Join(environment, ", "))
	} else if !hasOverrides {
		s.r.println()
		s.r.println("  No author, committer or transport overrides configured.")
	}
}

// printSubHelp renders mode-specific help for `gid account` and `gid use`.
func printSubHelp(r *renderer, mode string) {
	switch mode {
	case "account":
		r.heading("GID · Account")
		r.println("  Resolve the GitHub profile for this directory.")
		r.println()
		r.println("  Options:")
		r.println("    --porcelain       PROFILE<TAB>SSH_HOST<TAB>GH_CONFIG_DIR<TAB>ORIGIN")
		r.println("    --profile NAME    resolve as if NAME were explicit")
		r.println("    --owner OWNER     resolve as if OWNER/REPO were the target")
		r.println("    --url URL         resolve as if URL were the target remote")
	case "use":
		r.heading("GID · Use")
		r.println("  Map this directory to a profile, or remove its mapping.")
		r.println()
		r.println("  Usage: gid use [--file FILE] PROFILE")
		r.println("         gid use [--file FILE] --remove")
	}
}

func printHelp(r *renderer) {
	const helpCommand = "gid help, -h, --help"
	r.heading("GID")
	r.println("  Git and GitHub identity diagnostics.")
	r.println()
	r.println("  check and ssh contact SSH and the GitHub CLI.")
	r.println("  check --offline skips both probes.")
	r.println("  account, check, ssh and use work outside a Git repository.")
	r.println()
	r.fields(2, len([]rune(helpCommand)),
		"gid", "Inspect identity and configuration",
		"gid account", "Resolve the GitHub profile (--porcelain for scripts)",
		"gid check", "Validate identity and authentication",
		"gid check --offline", "Validate local configuration only",
		"gid ssh", "Verify SSH authentication",
		"gid remotes", "Inspect remote configuration",
		"gid use PROFILE", "Map this directory to a profile (--file FILE)",
		"gid use --remove", "Remove this directory's mapping",
		helpCommand, "Show help")
}
