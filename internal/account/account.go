// Package account resolves which GitHub identity applies to a directory.
//
// Resolution is layered from the most explicit signal to the least: an
// environment or target override, the GitHub owner or SSH alias of the subject
// being acted on, the repository's own remotes, a path mapping, and finally the
// configured default profile. Strict separation is enforced: independent
// claims naming different profiles are an error, never a guess. The default
// profile is a fallback, not a claim.
package account

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/divijg19/Keen/internal/env"
	"github.com/divijg19/Keen/internal/git"
	"github.com/divijg19/Keen/internal/pathx"
)

// ErrNoProfile reports that no GitHub profile could be resolved.
var ErrNoProfile = errors.New("no GitHub profile configured")

// Target carries explicit hints about the subject being acted on. Empty fields
// are ignored; Profile is an override, while Owner and URL are claims that must
// agree with the rest of the directory's configuration.
type Target struct {
	Profile string
	Owner   string
	URL     string
}

// Resolution is the effective GitHub identity for a directory together with
// where it came from. Profile is the GitHub login; it is also the key into the
// [gid "profile.<login>"] table.
type Resolution struct {
	Profile     string
	SSHHost     string
	GHConfigDir string
	Origin      string
}

// Resolver reads identity configuration through Git in a fixed directory.
type Resolver struct {
	Config git.Config
}

// New returns a resolver rooted at dir. The directory may not exist yet; path
// mappings are matched against it and Git queries run from its nearest
// existing ancestor.
func New(dir string) Resolver {
	return Resolver{Config: git.Config{Runner: git.Runner{Dir: dir}}}
}

type profile struct {
	name        string
	sshHost     string
	ghConfigDir string
}

func (p profile) resolution(origin string) Resolution {
	return Resolution{
		Profile:     p.name,
		SSHHost:     p.sshHost,
		GHConfigDir: p.ghConfigDir,
		Origin:      origin,
	}
}

// claim is one positive statement about the applicable profile and the
// evidence that produced it.
type claim struct {
	p      profile
	origin string
}

// ConflictError reports independent claims naming different GitHub profiles.
// Callers decide whether to refuse (the strict default) or surface it.
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string { return e.Message }

// configData is one batched read of every configuration input resolution
// needs: profiles, path mappings, the default profile, and remote URLs.
type configData struct {
	profiles       map[string]profile
	paths          []git.Entry
	defaultProfile string
	hasDefault     bool
	remotes        map[string][]git.Entry
}

// Resolve returns the identity that applies to the resolver's directory.
func (r Resolver) Resolve(target Target) (Resolution, error) {
	cfg := r.config()
	dir, err := r.physicalDir()
	if err != nil {
		return Resolution{}, err
	}
	data, root, err := readConfig(cfg)
	if err != nil {
		return Resolution{}, err
	}
	byHost, err := hostIndex(data.profiles)
	if err != nil {
		return Resolution{}, err
	}

	// Explicit overrides win outright.
	for _, want := range []struct{ name, origin string }{
		{env.Lookup(cfg.Runner.Env, "GID_PROFILE"), "environment GID_PROFILE"},
		{target.Profile, "target profile"},
	} {
		if want.name == "" {
			continue
		}
		p, ok := lookup(data.profiles, want.name)
		if !ok {
			return Resolution{}, fmt.Errorf("%s: unknown profile %q", want.origin, want.name)
		}
		return p.resolution(want.origin), nil
	}

	var claims []claim
	if target.Owner != "" {
		if p, ok := lookup(data.profiles, target.Owner); ok {
			claims = append(claims, claim{p, "target owner " + target.Owner})
		}
	}
	if target.URL != "" {
		for _, name := range profileNames(target.URL, data.profiles, byHost) {
			claims = append(claims, claim{
				data.profiles[strings.ToLower(name)],
				"target URL " + git.RedactURL(target.URL),
			})
		}
	}
	claims = append(claims, remoteClaims(data, root, byHost)...)
	if p, origin, ok, err := pathProfile(data.paths, dir, data.profiles, env.Lookup(cfg.Runner.Env, "HOME")); err != nil {
		return Resolution{}, err
	} else if ok {
		claims = append(claims, claim{p, origin})
	}
	if res, ok, err := mergeClaims(claims); err != nil {
		return Resolution{}, err
	} else if ok {
		return res, nil
	}

	if data.hasDefault && data.defaultProfile != "" {
		p, found := lookup(data.profiles, data.defaultProfile)
		if !found {
			return Resolution{}, fmt.Errorf("git config gid.defaultProfile: unknown profile %q", data.defaultProfile)
		}
		return p.resolution("default profile"), nil
	}
	return Resolution{}, ErrNoProfile
}

// readConfig batches every configuration query into one Git process and, when
// a repository exists, resolves its root in a second. Remote URLs are read in
// the same call as identity settings.
func readConfig(cfg git.Config) (configData, string, error) {
	pattern := `^gid\..*`
	if !cfg.Global {
		pattern = `^(gid\..*|remote\..*\.url)$`
	}
	entries, err := cfg.Entries(pattern)
	if err != nil {
		return configData{}, "", err
	}
	home := env.Lookup(cfg.Runner.Env, "HOME")
	xdg := env.Lookup(cfg.Runner.Env, "XDG_CONFIG_HOME")
	data := configData{
		profiles: make(map[string]profile),
		remotes:  make(map[string][]git.Entry),
	}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Key, "gid.profile."):
			name, field, ok := strings.Cut(strings.TrimPrefix(e.Key, "gid.profile."), ".")
			if !ok || name == "" {
				continue
			}
			// Git lowercases section and variable names; GitHub logins are
			// case-insensitive. Key by lower-case login, keep display spelling.
			key := strings.ToLower(name)
			p := data.profiles[key]
			p.name = name
			switch strings.ToLower(field) {
			case "sshhost":
				p.sshHost = e.Value
			case "ghconfigdir":
				p.ghConfigDir = pathx.ExpandHome(e.Value, home)
			}
			data.profiles[key] = p
		case strings.HasPrefix(e.Key, "gid.path:"):
			if strings.HasSuffix(e.Key, ".profile") {
				data.paths = append(data.paths, e)
			}
		case e.Key == "gid.defaultprofile":
			data.defaultProfile, data.hasDefault = e.Value, true
		case strings.HasPrefix(e.Key, "remote.") && strings.HasSuffix(e.Key, ".url"):
			name := strings.TrimSuffix(strings.TrimPrefix(e.Key, "remote."), ".url")
			data.remotes[name] = append(data.remotes[name], e)
		}
	}
	// The gh config directory follows a convention unless a profile sets it
	// explicitly: the default profile shares ~/.config/gh, every other login
	// gets its own directory.
	for key, p := range data.profiles {
		if p.ghConfigDir == "" {
			p.ghConfigDir = ghConfigDirFor(p.name, data.defaultProfile, data.hasDefault, xdg, home)
			data.profiles[key] = p
		}
	}

	root := ""
	if !cfg.Global {
		if value, err := cfg.Root(); err == nil {
			root = value
		}
	}
	return data, root, nil
}

// ghConfigDirFor implements the shared gh directory convention.
func ghConfigDirFor(name, defaultProfile string, hasDefault bool, xdg, home string) string {
	base := xdg
	if base == "" {
		if home == "" {
			return ""
		}
		base = filepath.Join(home, ".config")
	}
	root := filepath.Join(base, "gh")
	if hasDefault && strings.EqualFold(name, defaultProfile) {
		return root
	}
	return filepath.Join(root, strings.ToLower(name))
}

// hostIndex maps SSH aliases to profiles and rejects two profiles sharing one
// alias: the choice would otherwise depend on map iteration order.
func hostIndex(profiles map[string]profile) (map[string]string, error) {
	names := make([]string, 0, len(profiles))
	for name := range profiles {
		names = append(names, name)
	}
	slices.Sort(names)
	byHost := make(map[string]string, len(profiles))
	for _, name := range names {
		p := profiles[name]
		if p.sshHost == "" {
			continue
		}
		host := strings.ToLower(p.sshHost)
		if other, ok := byHost[host]; ok {
			return nil, fmt.Errorf("gid.profile.%s and gid.profile.%s share sshHost %q",
				other, p.name, p.sshHost)
		}
		byHost[host] = p.name
	}
	return byHost, nil
}

// remoteClaims maps every GitHub remote URL of the repository to a profile.
// Global-scope resolution deliberately ignores remotes: a new repository must
// not inherit the identity of the repository that happens to contain it.
func remoteClaims(data configData, root string, byHost map[string]string) []claim {
	if root == "" || len(data.remotes) == 0 {
		return nil
	}
	names := make([]string, 0, len(data.remotes))
	for name := range data.remotes {
		names = append(names, name)
	}
	slices.Sort(names)

	seen := make(map[string]bool)
	var claims []claim
	for _, remote := range names {
		for _, e := range data.remotes[remote] {
			for _, name := range profileNames(e.Value, data.profiles, byHost) {
				key := strings.ToLower(name)
				if seen[key] {
					continue
				}
				seen[key] = true
				claims = append(claims, claim{
					data.profiles[key],
					fmt.Sprintf("remote %s %s", remote, git.RedactURL(e.Value)),
				})
			}
		}
	}
	slices.SortFunc(claims, func(a, b claim) int {
		return strings.Compare(strings.ToLower(a.p.name), strings.ToLower(b.p.name))
	})
	return claims
}

// pathProfile selects the longest absolute [gid "path:<prefix>"] mapping that
// contains dir. A later entry wins a length tie, matching Git's scope ordering.
func pathProfile(entries []git.Entry, dir string, profiles map[string]profile, home string) (profile, string, bool, error) {
	var best profile
	var bestOrigin, bestPrefix string
	for _, e := range entries {
		rawPrefix := strings.TrimSuffix(strings.TrimPrefix(e.Key, "gid.path:"), ".profile")
		prefix := filepath.Clean(pathx.ExpandHome(rawPrefix, home))
		if !filepath.IsAbs(prefix) {
			return profile{}, "", false, fmt.Errorf("gid.path entry must be absolute: %s", rawPrefix)
		}
		if dir != prefix && !strings.HasPrefix(dir, prefix+string(filepath.Separator)) {
			continue
		}
		if bestPrefix != "" && len(prefix) < len(bestPrefix) {
			continue
		}
		p, ok := lookup(profiles, e.Value)
		if !ok {
			return profile{}, "", false, fmt.Errorf("gid.path %s: unknown profile %q", rawPrefix, e.Value)
		}
		best, bestPrefix = p, prefix
		bestOrigin = fmt.Sprintf("path map %s (%s)", e.Origin, prefix)
	}
	return best, bestOrigin, bestPrefix != "", nil
}

// profileNames returns the profiles a remote URL names: an SSH host alias from
// the profile table, or a GitHub owner that is itself a profile.
func profileNames(raw string, profiles map[string]profile, byHost map[string]string) []string {
	u, ok := git.ParseRemoteURL(raw)
	if !ok {
		return nil
	}
	host := strings.ToLower(u.Host)
	var names []string
	if name, ok := byHost[host]; ok {
		names = append(names, name)
	}
	if host == "github.com" || host == "ssh.github.com" {
		if owner := ownerFromURL(raw); owner != "" {
			if p, ok := lookup(profiles, owner); ok && !slices.Contains(names, p.name) {
				names = append(names, p.name)
			}
		}
	}
	return names
}

// ownerFromURL extracts the first path segment (the owner) of a remote URL in
// scheme or scp-like form. Local paths yield "".
func ownerFromURL(raw string) string {
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
		if j := strings.Index(s, "/"); j >= 0 {
			s = s[j+1:]
		} else {
			return ""
		}
	} else if i := strings.Index(s, ":"); i >= 0 {
		s = s[i+1:]
	} else {
		return ""
	}
	owner, _, _ := strings.Cut(strings.TrimPrefix(s, "/"), "/")
	return strings.TrimSuffix(owner, ".git")
}

// mergeClaims reduces claims to one profile. Two different profiles are a
// strict-separation violation; the same profile claimed twice is one answer.
func mergeClaims(claims []claim) (Resolution, bool, error) {
	first := make(map[string]claim, len(claims))
	var names []string
	for _, c := range claims {
		key := strings.ToLower(c.p.name)
		if _, ok := first[key]; ok {
			continue
		}
		first[key] = c
		names = append(names, key)
	}
	slices.Sort(names)
	switch len(names) {
	case 0:
		return Resolution{}, false, nil
	case 1:
		c := first[names[0]]
		return c.p.resolution(c.origin), true, nil
	}
	parts := make([]string, len(names))
	for i, name := range names {
		c := first[name]
		parts[i] = fmt.Sprintf("%s (%s)", c.p.name, c.origin)
	}
	return Resolution{}, false, &ConflictError{Message: fmt.Sprintf("conflicting GitHub profiles: %s", strings.Join(parts, ", "))}
}

// config targets Git queries at the nearest existing ancestor so resolution
// also works for a directory that is about to be created.
func (r Resolver) config() git.Config {
	c := r.Config
	dir := c.Runner.Dir
	if dir == "" {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return c
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return c
	}
	if existing := existingAncestor(abs); existing != "" {
		c.Runner.Dir = existing
	}
	return c
}

// physicalDir is the resolver directory made absolute and, for the part that
// exists, freed of symlinks so path mappings compare physical locations.
func (r Resolver) physicalDir() (string, error) {
	return pathx.ResolveExisting(r.Config.Runner.Dir)
}

func existingAncestor(p string) string {
	for {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return ""
		}
		p = parent
	}
}

func lookup(profiles map[string]profile, name string) (profile, bool) {
	p, ok := profiles[strings.ToLower(name)]
	return p, ok
}
