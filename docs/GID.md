# gid — Git Identity Diagnostics

`gid` is Keen's Git identity applet. It reports the identity Git will use,
signing configuration, remote transport policy, and where every identity
setting came from. It never changes authentication or prints credentials; the
only write is `gid use`, which manages a path mapping on request.

```bash
gid                 # identity, signing, remotes, configuration origins
gid remotes         # validate GitHub remote transports
gid use work     # map this directory to a profile
gid check --offline # validate local configuration only
gid help            # usage

keen gid            # the same applet through the keen entrypoint
```

## Modes

| Mode | Purpose |
|---|---|
| `gid` | Inspect effective and configured identity, signing, remotes, and configuration origins. |
| `gid account` | Resolve and display the GitHub profile for this directory (`--porcelain`, `--profile`, `--owner`, `--url`). |
| `gid remotes` | Inspect remotes and validate GitHub SSH transport aliases. |
| `gid check` | Validate identity and authentication. |
| `gid check --offline` | Validate local configuration without the SSH/GitHub CLI probes. |
| `gid ssh` | Verify SSH authentication. |
| `gid use PROFILE` | Map this directory to a profile in `~/.gitconfig-local` (`--file` overrides). |
| `gid use --remove` | Remove this directory's mapping. |
| `gid help`, `-h`, `--help` | Show help. |

`gid check` and `gid ssh` contact the network (SSH and the GitHub CLI). They
verify the authenticated account against the resolved account but never change
configuration or credentials. `gid check --offline` skips both probes.

`gid` and `gid remotes` inspect a repository. Outside a working tree, `gid`
reports the resolved account, transport, and origin, and `gid remotes` says
there is nothing to inspect. `gid check` runs repository checks only inside a
tree; `gid ssh` and `gid use` work anywhere.

## Identity Model

`gid` recognizes two independent identity axes:

- **Commit identity** — `user.name`, `user.email`, and signing settings. `gid`
  asks Git for the effective identity (`git var GIT_AUTHOR_IDENT` /
  `GIT_COMMITTER_IDENT`) and compares it with the identity resolved from
  configuration alone (environment overrides removed,
  `user.useConfigOnly=true`). Git's precedence is never reimplemented.
- **Account identity** - resolved by the account resolver:
  `[gid "profile.<login>"]` definitions, `[gid "path:<dir>"]` mappings, and the
  repository's remotes. These
  select the SSH key and the GitHub CLI credential for the current directory.
  Independent sources naming different profiles are an error, never a guess,
  and the default profile is a fallback rather than a claim.

## Account Resolution

`gid account` resolves, in order: an explicit override (`--profile`,
`GID_PROFILE`), the subject being acted on (`--owner`, `--url`), the
repository's remotes (SSH alias or GitHub owner), a path mapping
(`[gid "path:<dir>"]`), and finally `gid.defaultProfile`. The
default is a fallback, not a claim, so an explicit subject can select a profile
from a directory with no stronger signal. Two independent sources naming
different profiles are refused.

`gid account --porcelain` prints
`PROFILE<TAB>SSH_HOST<TAB>GH_CONFIG_DIR<TAB>ORIGIN`; a conflict exits `3`.
Path mappings are managed with `gid use PROFILE` / `gid use --remove`.

The GitHub CLI directory follows a convention unless a profile overrides it:
`~/.config/gh` for the default profile and `~/.config/gh/<login>` otherwise
(`ghConfigDir` in `[gid "profile.<login>"]`).

A GitHub remote is accepted only when it uses SSH as `git@<SSH host>`.
Every alias other than the literal `github.com` / `ssh.github.com` must
actually resolve (via the local SSH configuration) to one of those hosts.
A `github-*` name is not trusted by its prefix alone. Non-GitHub remotes are
outside the policy and are listed without a transport verdict.

Before `gid ssh` connects, it applies the same rule to the resolved SSH host:
a host that does not resolve to GitHub fails without opening a connection.
The SSH host selects the key and the GitHub CLI credential, so `gid` always
reports where it was resolved from.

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
| `1` | A check failed, Git is unavailable, or account resolution failed. |
| `2` | Invalid invocation. |
| `3` | `gid account`: conflicting GitHub profiles (independent sources disagree). |

`gid check` runs the identity, signing, path-mapping, remote, SSH, and GitHub
CLI checks in order and summarizes them as `passed · warnings · failed`. The
set varies with context: outside a repository, repository checks are skipped
with a warning, and `--offline` skips the network probes. It exits `1` only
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
