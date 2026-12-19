package gid

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/divijg19/Keen/internal/account"
	"github.com/divijg19/Keen/internal/env"
	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/pathx"
)

// runUse writes or removes a [gid "path:<directory>"] mapping in the
// machine-local Git configuration. Path mappings are the identity source that
// also works outside a repository, so this is where they are managed.
func (s *session) runUse(inv invocation) int {
	s.r.heading("GID · Use")
	dir := s.cfg.Runner.Dir
	if dir == "" {
		var err error
		dir, err = filepath.Abs(".")
		if err != nil {
			return s.r.result("FAIL", "Path", "Could not determine the working directory")
		}
	}
	physical, err := pathx.ResolveExisting(dir)
	if err != nil {
		return s.r.result("FAIL", "Path", "Could not resolve the working directory")
	}
	home := env.Lookup(s.cfg.Runner.Env, "HOME")
	file := inv.file
	if file == "" {
		if home == "" {
			return s.r.result("FAIL", "Config", "Could not determine the home directory")
		}
		file = filepath.Join(home, ".gitconfig-local")
	}
	file = pathx.ExpandHome(file, home)
	if !filepath.IsAbs(file) {
		file = filepath.Join(physical, file)
	}
	key := "gid.path:" + physical + ".profile"
	runner := git.Runner{Dir: physical}

	if !inv.remove {
		// A profile the resolver does not know would break every later
		// command in this tree, so refuse it before writing.
		if _, err := account.New(physical).Resolve(account.Target{Profile: inv.profile}); err != nil {
			return s.r.result("FAIL", "Profile", err.Error())
		}
	}

	if inv.remove {
		res := runner.Run("config", "--file", file, "--unset-all", key)
		switch res.ExitCode {
		case 0:
			s.r.result("PASS", "Config", fmt.Sprintf("Removed mapping for %s from %s", shortPath(physical), shortPath(file)))
		case 5:
			s.r.result("PASS", "Config", fmt.Sprintf("No mapping for %s in %s", shortPath(physical), shortPath(file)))
		default:
			return s.r.result("FAIL", "Config", "Could not update "+shortPath(file), strings.TrimSpace(res.Stderr))
		}
	} else {
		res := runner.Run("config", "--file", file, "--replace-all", key, inv.profile)
		if res.ExitCode != 0 || res.Err != nil {
			return s.r.result("FAIL", "Config", "Could not update "+shortPath(file), strings.TrimSpace(res.Stderr))
		}
		s.r.result("PASS", "Config", fmt.Sprintf("Mapped %s to %s in %s",
			shortPath(physical), inv.profile, shortPath(file)))
	}

	resolution, err := account.New(physical).Resolve(account.Target{})
	if err != nil {
		var conflict *account.ConflictError
		if errors.As(err, &conflict) {
			action := "Mapping written"
			if inv.remove {
				action = "Mapping removed"
			}
			s.r.result("FAIL", "Profile", action+"; resolution is still conflicting: "+err.Error())
			return 1
		}
		return s.r.result("FAIL", "Profile", err.Error())
	}
	s.r.println()
	s.r.fields(2, 12,
		"Path", shortPath(physical),
		"Profile", resolution.Profile,
		"Source", displayOrigin(resolution.Origin))
	if !inv.remove {
		switch {
		case !s.fileIncluded(file, home):
			s.r.println("  Note: this file is not included by the Git configuration; the mapping will not apply.")
		case !strings.Contains(resolution.Origin, "path map"):
			s.r.println("  Note: another source takes precedence here; the mapping is stored but not effective.")
		}
	}
	return 0
}

// fileIncluded reports whether path appears in the active include chain.
func (s *session) fileIncluded(path, home string) bool {
	entries, err := s.cfg.Entries(`^include\.`)
	if err != nil {
		return false
	}
	want := filepath.Clean(path)
	for _, e := range entries {
		if filepath.Clean(pathx.ExpandHome(e.Value, home)) == want {
			return true
		}
	}
	return false
}
