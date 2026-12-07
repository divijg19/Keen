package gid

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/divijg19/Keen/internal/git"
)

const usageLine = "Usage: gid [check|ssh|remotes|help|-h|--help]"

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
	mode, ok := parseMode(args)
	if !ok {
		_, _ = fmt.Fprintln(errOut, usageLine)
		_, _ = fmt.Fprintln(errOut, "Run 'gid --help' for help.")
		return 2
	}
	r := newRenderer(out)
	if mode == "help" || mode == "-h" || mode == "--help" {
		printHelp(r)
		return 0
	}
	if _, err := exec.LookPath("git"); err != nil {
		return r.result("FAIL", "Git", "git is unavailable")
	}
	cfg := git.Config{Runner: git.Runner{Dir: dir}}
	inside, _ := cfg.InsideWorkTree()
	// `ssh` needs only account/transport configuration, which Git resolves
	// outside a repository too. Every other mode inspects a repository.
	if !inside && mode != "ssh" {
		return r.result("FAIL", "Git", "Not inside a Git working tree (gid ssh works anywhere)")
	}
	root, branch := "", ""
	if inside {
		var err error
		root, err = cfg.Root()
		if err != nil {
			return r.result("FAIL", "Git", "Could not resolve the repository root")
		}
		branch, _ = cfg.Branch()
	}
	accountEntry, _, _ := cfg.GetWithOrigin("gid.account")
	hostEntry, _, _ := cfg.GetWithOrigin("gid.sshHost")

	s := &session{
		cfg:          cfg,
		r:            r,
		probes:       p,
		root:         root,
		branch:       branch,
		account:      accountEntry.Value,
		sshHost:      hostEntry.Value,
		accountEntry: accountEntry,
		hostEntry:    hostEntry,
	}

	switch mode {
	case "ssh":
		return s.runSSH()
	case "remotes":
		return s.runRemotes()
	case "check":
		return s.runCheck()
	default:
		return s.runInfo()
	}
}

func (s *session) runSSH() int {
	s.r.heading("GID · SSH")
	fields := []string{"SSH host", s.sshHost, "Expected", s.account}
	s.r.fields(2, 12, s.scopeFields(fields)...)
	s.r.println()
	return s.sshCheck()
}

func (s *session) runRemotes() int {
	s.r.heading("GID · Remotes")
	if s.remotes("remotes") == 1 {
		return 1
	}
	return 0
}

func (s *session) runCheck() int {
	s.r.heading("GID · Check")
	fields := []string{"Repository", filepath.Base(s.root), "Account", s.account}
	s.r.fields(2, 12, s.scopeFields(fields)...)
	return s.check()
}

func (s *session) runInfo() int {
	s.r.heading("GID")
	s.r.fields(2, 12,
		"Root", shortPath(s.root),
		"Branch", branchLabel(s.branch),
		"Account", s.account)
	s.identity()
	s.signingInfo()
	s.r.section("Authentication")
	s.r.fields(2, 12, "SSH host", s.sshHost)
	remoteStatus := s.remotes("info")
	s.origins()
	s.r.println()
	s.r.println("  Configuration only. Run `gid check` for diagnostics.")
	if remoteStatus == 1 {
		return 1
	}
	return 0
}

func parseMode(args []string) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	if len(args) > 1 {
		return "", false
	}
	switch args[0] {
	case "check", "ssh", "remotes", "help", "-h", "--help":
		return args[0], true
	}
	return "", false
}

func branchLabel(branch string) string {
	if branch == "" {
		return "detached"
	}
	return branch
}

type session struct {
	cfg          git.Config
	r            *renderer
	probes       probes
	root         string
	branch       string
	account      string
	sshHost      string
	accountEntry git.Entry
	hostEntry    git.Entry
}

// scopeFields appends advisory fields when gid.account or gid.sshHost comes
// from repository-local configuration. Those values select SSH keys and gh
// credentials, so their scope is part of the authentication context even
// though it does not change the check count.
func (s *session) scopeFields(fields []string) []string {
	for _, item := range []struct {
		key   string
		entry git.Entry
	}{
		{"gid.account", s.accountEntry},
		{"gid.sshHost", s.hostEntry},
	} {
		if item.entry.Scope != "local" && item.entry.Scope != "worktree" {
			continue
		}
		fields = append(fields, item.key, item.entry.Scope+" · "+item.entry.Origin)
	}
	return fields
}

func (s *session) origins() {
	s.r.section("Configuration origins")

	keys := []string{
		"gid.account", "gid.sshHost",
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

func printHelp(r *renderer) {
	const helpCommand = "gid help, -h, --help"
	r.heading("GID")
	r.println("  Git and GitHub identity diagnostics.")
	r.println()
	r.println("  check and ssh contact SSH and the GitHub CLI.")
	r.println("  ssh works outside a Git repository; other modes need a work tree.")
	r.println()
	r.fields(2, len([]rune(helpCommand)),
		"gid", "Inspect identity and configuration",
		"gid check", "Validate identity and authentication",
		"gid ssh", "Verify SSH authentication",
		"gid remotes", "Inspect remote configuration",
		helpCommand, "Show help")
}
