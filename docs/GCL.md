# gcl — Account-Aware GitHub Cloning

`gcl` clones a GitHub repository through the identity configured for the
current directory. It resolves the SSH host alias, verifies that the alias
actually reaches GitHub, and forwards the rest of the command line to
`git clone`.

```bash
gcl OWNER REPO
gcl --host github-work OWNER REPO
gcl --https OWNER REPO
gcl OWNER REPO --depth 1
gcl git@github.com:OWNER/REPO.git
gcl https://github.com/OWNER/REPO.git --depth 1
gcl github.com/OWNER/REPO
```

## Usage

```text
gcl [OPTIONS] <OWNER REPO | LINK> [CLONE_OPTIONS]
```

| Option | Meaning |
|---|---|
| `-H, --host HOST` | SSH host alias to use instead of the resolved profile's host (OWNER REPO form only). |
| `--https` | Clone over HTTPS from `github.com` instead of SSH (OWNER REPO form only). |
| `-h, --help` | Show help. |

Options are recognized only before the first positional argument. Everything
after `OWNER REPO` is passed to `git clone` unchanged, so flags such as
`--depth`, `--branch`, or `--recurse-submodules` keep their Git meaning.

## Host Resolution

- SSH (default): `--host` if given, otherwise the SSH host of the profile
  resolved for `OWNER` (see `gid account`). Profiles come from
  `[gid "profile.<login>"]`; a path mapping supplies the tree's profile outside
  a repository.
- A target that names a different profile than the current tree is refused:
  the two identities are strictly separated and never silently mixed.
- The host must be a syntactically valid alias and must resolve through the
  local SSH configuration to `github.com` or `ssh.github.com`. A `github-*`
  name is not trusted by its prefix alone.
- HTTPS (`--https`): the host alias is not used for the URL, but the same
  strict profile check still applies. The URL is
  `https://github.com/OWNER/REPO.git`.

The resulting URL is `git@HOST:OWNER/REPO.git` or the HTTPS form above.

## Links

Instead of `OWNER REPO`, the first positional argument may be a complete clone
source. Anything containing `://`, matching Git's scp-like `[user@]host:path`
syntax, naming an existing path-like filesystem path, or using explicit path
syntax (`/`, `./`, `../`) is treated as a link, including SSH links such as
`git@github.com:OWNER/REPO.git` and local repositories. A bare directory name
must be written as `./name`; `gcl OWNER REPO` always means the two-argument
form. `OWNER/REPO` in one argument is shorthand for `OWNER REPO` when no local
path matches.

- The link is passed to `git clone` unchanged; Keen does not rewrite it,
  except that a bare `github.com/OWNER/REPO` address is completed with
  `https://`.
- An SSH link to canonical `github.com` is also passed through, but `gcl`
  warns when no `IdentityFile` is configured for that host, since pushes
  would use whatever default key SSH offers.
- `--host` and `--https` do not apply to links and are rejected with a usage
  error rather than silently ignored.
- URL validation belongs to Git and SSH for an explicitly supplied link; the
  alias-to-GitHub policy applies only to the `OWNER REPO` form where `gcl`
  chooses the host.
- Everything after the link is forwarded to `git clone` verbatim: options and
  an optional destination directory. Git accepts options on either side of the
  repository URL.

## Validation

- `OWNER` must be a valid GitHub login (`[A-Za-z0-9][A-Za-z0-9-]*`).
- `REPO` must match `[A-Za-z0-9_.-]+`.
- A missing, malformed, or non-GitHub SSH host is rejected before cloning the
  `OWNER REPO` form.

## Exit Status

| Code | Meaning |
|---|---|
| `0` | Clone completed. |
| `2` | Invalid invocation, missing/malformed host, alias not resolving to GitHub, or a cross-profile conflict. |
| `127` | `git` is unavailable. |
| other | `git clone`'s own exit status. |

## Notes

- `gcl` does not change the caller's working directory; `git clone` creates the
  repository directory.
- Credentials remain the responsibility of SSH and the GitHub CLI credential
  helper. `gcl` never reads, prints, or stores them.
- Clone output and progress come from Git itself.
