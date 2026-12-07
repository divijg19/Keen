package gid

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
)

// probes bundles the external capabilities authentication checks depend on.
// Tests inject fakes so no test ever invokes ssh, gh, or the network.
type probes struct {
	lookPath  func(string) (string, error)
	sshConfig func(host, user, port string) (string, error)
	sshAuth   func(host string) (output string, exitCode int)
	ghLogin   func() (string, error)
}

func defaultProbes() probes {
	return probes{
		lookPath:  exec.LookPath,
		sshConfig: defaultSSHConfig,
		sshAuth:   defaultSSHAuth,
		ghLogin:   defaultGHLogin,
	}
}

// defaultSSHConfig resolves an SSH host alias exactly as the OpenSSH client
// would, without connecting.
func defaultSSHConfig(host, user, port string) (string, error) {
	args := []string{"-G", "-o", "CanonicalizeHostname=no"}
	if user != "" {
		args = append(args, "-l", user)
	}
	if port != "" {
		args = append(args, "-p", port)
	}
	args = append(args, "--", host)
	out, err := exec.Command("ssh", args...).Output()
	return string(out), err
}

// defaultSSHAuth performs the hardened, non-interactive GitHub SSH probe. It
// never allocates a TTY, never forwards agent/ports, never consults the user's
// control sockets, and enforces host-key checking. GitHub denies shell access
// with exit 1 even after successful authentication, so both 0 and 1 are
// meaningful; the caller decides what the banner means.
func defaultSSHAuth(host string) (string, int) {
	cmd := exec.Command("ssh",
		"-nT",
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout=8",
		"-o", "StrictHostKeyChecking=yes",
		"-o", "CheckHostIP=no",
		"-o", "UpdateHostKeys=no",
		"-o", "AddKeysToAgent=no",
		"-o", "ControlPath=none",
		"-o", "PermitLocalCommand=no",
		"-o", "ClearAllForwardings=yes",
		"-o", "ForwardAgent=no",
		"-o", "RemoteCommand=none",
		// Never let user configuration redirect the probe through a proxy.
		"-o", "ProxyCommand=none",
		"-o", "ProxyJump=none",
		"--", "git@"+host,
	)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output

	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			// The shell reports 127 when the command cannot be executed.
			code = 127
		}
	}
	return output.String(), code
}

// defaultGHLogin asks the GitHub CLI which account the active token belongs to.
// It reports the token actually in use and never enumerates stored accounts.
func defaultGHLogin() (string, error) {
	cmd := exec.Command("gh", "api", "--hostname", "github.com", "--method", "GET", "user", "--jq", ".login")
	cmd.Env = append(filteredEnv(os.Environ(),
		"GH_PROMPT_DISABLED", "GH_NO_UPDATE_NOTIFIER", "GH_NO_EXTENSION_UPDATE_NOTIFIER"),
		"GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1",
		"GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
	)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// filteredEnv returns env with the named variables removed, so appended
// overrides are authoritative instead of competing duplicates.
func filteredEnv(env []string, keys ...string) []string {
	drop := make(map[string]bool, len(keys))
	for _, key := range keys {
		drop[key] = true
	}
	out := make([]string, 0, len(env))
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if drop[name] {
			continue
		}
		out = append(out, entry)
	}
	return out
}
