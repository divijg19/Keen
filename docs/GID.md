# gid — Git Identity Diagnostics

`gid` is Keen's read-only Git identity applet. It reports the identity Git will
use, signing configuration, remote transport policy, and where every identity
setting came from. It never writes configuration, changes authentication, or
prints credentials.

```bash
gid                 # identity, signing, remotes, configuration origins
gid remotes         # validate GitHub remote transports
gid help            # usage

keen gid            # the same applet through the keen entrypoint
```

## Modes

| Mode | Purpose |
|---|---|
| `gid` | Inspect effective and configured identity, signing, remotes, and configuration origins. |
| `gid remotes` | Inspect remotes and validate GitHub SSH transport aliases. |
| `gid check` | Validate identity and authentication. |
| `gid ssh` | Verify SSH authentication. |
| `gid help`, `-h`, `--help` | Show help. |

`gid check` and `gid ssh` contact the network (SSH and the GitHub CLI). They
verify the authenticated account against `gid.account` but never change
configuration or credentials. All modes are read-only.

Repository modes (`gid`, `gid remotes`, `gid check`) require a Git working
tree. `gid ssh` needs only the account and SSH configuration, which Git also
resolves outside a repository, so it can verify a global identity from any
directory.

## Identity Model

`gid` recognizes two independent identity axes:

- **Commit identity** — `user.name`, `user.email`, and signing settings. `gid`
  asks Git for the effective identity (`git var GIT_AUTHOR_IDENT` /
  `GIT_COMMITTER_IDENT`) and compares it with the identity resolved from
  configuration alone (environment overrides removed,
  `user.useConfigOnly=true`). Git's precedence is never reimplemented.
- **Account identity** — `gid.account` (GitHub login) and `gid.sshHost` (SSH
  host alias). These select the SSH key and the GitHub CLI credential for the
  current directory. Per-directory isolation is normally configured with
  `includeIf` in Git config, so `gid` reports the scope and origin of every
  setting rather than assuming a global value.

A GitHub remote is accepted only when it uses SSH as `git@<gid.sshHost>`.
Every alias other than the literal `github.com` / `ssh.github.com` must
actually resolve (via the local SSH configuration) to one of those hosts.
A `github-*` name is not trusted by its prefix alone. Non-GitHub remotes are
outside the policy and are listed without a transport verdict.

Before `gid ssh` connects, it applies the same rule to `gid.sshHost`: a host
that does not resolve to GitHub fails without opening a connection. When
`gid.account` or `gid.sshHost` is overridden by repository-local configuration,
`gid ssh` and `gid check` display that scope and origin, because those values
select SSH keys and GitHub CLI credentials.

## Output

- `Identity` — Name/Email when author and committer agree, plus a per-role
  comparison with configuration.
- `Signing` — format, key (or key command), and whether commit signing is
  enabled.
- `Authentication` / `Remotes` — SSH host and fetch/push URLs, with embedded
  credentials redacted.
- `Configuration origins` — each setting grouped by scope and file, plus the
  names (never values) of identity or transport environment overrides.

Color is used only when stdout is a terminal and `NO_COLOR` is unset. On a
terminal, long values wrap at the terminal width with continuation lines
aligned under their value column; piped output is never wrapped.

## Exit Status

| Code | Meaning |
|---|---|
| `0` | Report produced; `gid check` warnings do not fail. |
| `1` | A check failed, Git is unavailable, or a repository mode is not in a Git working tree. |
| `2` | Invalid invocation. |
| `3` | Internal warning result (mapped to `0` by the mode wrappers). |

`gid check` runs the identity, signing, remote, SSH, and GitHub CLI checks in
order and summarizes them as `passed · warnings · failed`. It exits `1` only
when at least one check fails.

## Notes

- SSH verification uses a non-interactive, hardened probe: batch mode, strict
  host-key checking, no agent forwarding, no port forwarding, no control
  sockets, no local command execution, and no proxy redirection
  (`ProxyCommand`/`ProxyJump` are cleared).
- The GitHub CLI check asks the active token who it belongs to (`gh api user`);
  it never lists stored accounts.
- Embedded URL credentials are redacted, and environment overrides are shown
  by name only.
