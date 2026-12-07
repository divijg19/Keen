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
```

## Usage

```text
gcl [OPTIONS] OWNER REPO [CLONE_OPTIONS]
```

| Option | Meaning |
|---|---|
| `-H, --host HOST` | SSH host alias to use instead of `gid.sshHost`. |
| `--https` | Clone over HTTPS from `github.com` instead of SSH. |
| `-h, --help` | Show help. |

Options are recognized only before the first positional argument. Everything
after `OWNER REPO` is passed to `git clone` unchanged, so flags such as
`--depth`, `--branch`, or `--recurse-submodules` keep their Git meaning.

## Host Resolution

- SSH (default): `--host` if given, otherwise the effective `gid.sshHost`.
- The host must be a syntactically valid alias and must resolve through the
  local SSH configuration to `github.com` or `ssh.github.com`. A `github-*`
  name is not trusted by its prefix alone.
- HTTPS (`--https`): the host alias is not consulted; the URL is
  `https://github.com/OWNER/REPO.git`.

The resulting URL is `git@HOST:OWNER/REPO.git` or the HTTPS form above.

## Validation

- `OWNER` must be a valid GitHub login (`[A-Za-z0-9][A-Za-z0-9-]*`).
- `REPO` must match `[A-Za-z0-9_.-]+`.
- A missing, malformed, or non-GitHub SSH host is rejected before cloning.

## Exit Status

| Code | Meaning |
|---|---|
| `0` | Clone completed. |
| `2` | Invalid invocation, missing/malformed host, or alias not resolving to GitHub. |
| `127` | `git` is unavailable. |
| other | `git clone`'s own exit status. |

## Notes

- `gcl` does not change the caller's working directory; `git clone` creates the
  repository directory.
- Credentials remain the responsibility of SSH and the GitHub CLI credential
  helper. `gcl` never reads, prints, or stores them.
- Clone output and progress come from Git itself.
