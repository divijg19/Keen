package gid

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// signingConfig is the resolved signing configuration shared by the
// informational and diagnostic signing surfaces.
type signingConfig struct {
	Format     string
	AutoSign   string // "true", "false", or "invalid"
	Key        string
	DefaultKey string
}

func (s *session) signingConfig() signingConfig {
	format, err := s.cfg.GetDefault("gpg.format", "openpgp")
	if err != nil {
		format = ""
	}
	key, _, _ := s.cfg.GetPath("user.signingKey")
	defaultKey, _, _ := s.cfg.Get("gpg.ssh.defaultKeyCommand")
	return signingConfig{
		Format:     format,
		AutoSign:   s.cfg.GetBoolString("commit.gpgsign", false),
		Key:        key,
		DefaultKey: defaultKey,
	}
}

// infoFields renders the compact signing summary used by the default report.
func (c signingConfig) infoFields() []string {
	format := c.Format
	if format == "ssh" {
		format = "SSH"
	}
	commits := "Disabled"
	switch c.AutoSign {
	case "true":
		commits = "Enabled"
	case "invalid":
		commits = "Invalid"
	}

	fields := []string{"Format", format}
	switch {
	case c.Key != "":
		fields = append(fields, "Key", shortPath(c.Key))
	case c.DefaultKey != "":
		fields = append(fields, "Key command", c.DefaultKey)
	default:
		fields = append(fields, "Key", "")
	}
	return append(fields, "Commits", commits)
}

// issues validates the SSH signing configuration without performing an
// operational signature test.
func (c signingConfig) issues(root string) []string {
	var issues []string
	if c.Format != "ssh" {
		issues = append(issues, fmt.Sprintf("Expected gpg.format=ssh; actual: %s.", c.Format))
	}
	if c.AutoSign != "true" {
		issues = append(issues, fmt.Sprintf("Expected commit.gpgSign=true; actual: %s.", c.AutoSign))
	}
	if c.Format == "ssh" {
		switch {
		case c.Key == "":
			if c.DefaultKey == "" {
				issues = append(issues, "No SSH signing key is configured.")
			}
		case !strings.HasPrefix(c.Key, "key::") && !strings.HasPrefix(c.Key, "ssh-"):
			path := c.Key
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			if !readableFile(path) {
				issues = append(issues, "Signing key file is missing or unreadable: "+shortPath(c.Key))
			}
		}
	}
	return issues
}

// signingInfo renders the signing summary in the default report.
func (s *session) signingInfo() {
	s.r.section("Signing")
	s.r.fields(2, 12, s.signingConfig().infoFields()...)
}

// signingCheck renders the signing diagnostic.
func (s *session) signingCheck() int {
	c := s.signingConfig()
	if issues := c.issues(s.root); len(issues) > 0 {
		return s.r.result("FAIL", "Signing", "SSH commit signing is misconfigured", issues...)
	}
	if c.Key == "" {
		return s.r.result("WARN", "Signing", "Signing key is selected by command; key availability was not checked")
	}
	return s.r.result("PASS", "Signing", "SSH signing configured")
}

// readableFile reports whether path is a regular, readable file.
func readableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
