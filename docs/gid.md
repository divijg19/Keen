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

`gid check` and `gid ssh` contact the network (SSH and the GitHub CLI). They are
reserved for the authentication release; the current release reports them as
unavailable. All other modes are local and read-only.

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

A GitHub remote is accepted only when it uses SSH as `git@<gid.sshHost>`. An
alias that is not the configured one must resolve (via the local SSH
configuration) to `github.com` or `ssh.github.com`. Non-GitHub remotes are
outside the policy and are listed without a transport verdict.

## Output

- `Identity` — Name/Email when author and committer agree, plus a per-role
  comparison with configuration.
- `Signing` — format, key (or key command), and whether commit signing is
  enabled.
- `Authentication` / `Remotes` — SSH host and fetch/push URLs, with embedded
  credentials redacted.
- `Configuration origins` — each setting grouped by scope and file, plus the
  names (never values) of identity or transport environment overrides.

Color is used only when stdout is a terminal and `NO_COLOR` is unset.

## Exit Status

| Code | Meaning |
|---|---|
| `0` | Report produced; warnings do not fail. |
| `1` | A check failed, Git is unavailable, or the directory is not a Git working tree. |
| `2` | Invalid invocation. |
| `3` | Internal warning result (mapped to `0` by the mode wrappers). |

## Availability

This release covers `gid`, `gid remotes`, and `gid help`. `gid ssh` and
`gid check` are completed by the authentication release.
