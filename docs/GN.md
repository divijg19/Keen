# gn — Repository Initialization

`gn` creates a directory, initializes a Git repository, and configures an SSH
origin from the identity configured for the invocation context. It is one of
the toolkit's two mutating commands (`gn` and `gcl`).

```bash
gn my-project
gn ~/Projects/my-project
gn .
```

## Usage

```text
gn [OPTIONS] <directory>
```

| Option | Meaning |
|---|---|
| `--account NAME` | GitHub account to use (an explicit override). |
| `--host HOST` | SSH host alias to use. |
| `--force` | Initialize a non-empty directory. |
| `--print-path` | Print only the resolved path (for shell shims). |
| `-h, --help` | Show help. |

The target is resolved like Fish's `path resolve`: the path becomes absolute,
symlinks in the existing prefix are resolved, and a not-yet-created suffix is
preserved.

## Identity Resolution

- The account and SSH host come from Keen's account resolver
  (`gid account`): explicit override, target, repository remotes, path
  mappings (`[gid "path:..."]`), then the default profile.
- Resolution for `gn` reads **global scope only**
  (`git config --global`): the caller's repository-local configuration is not
  inherited, while path mappings and profile definitions in the global include
  chain still apply. Include conditions that require a repository are not
  evaluated.
- The account must be a valid GitHub login and the SSH host a valid alias.
- The SSH alias must resolve through the local SSH configuration to
  `github.com` or `ssh.github.com`; a `github-*` prefix is not trusted alone.
- The origin is `git@HOST:ACCOUNT/REPOSITORY.git`.
- No identity is pinned into the new repository. Credential and account
  selection remain the job of SSH configuration and GitHub CLI auth
  resolution.

## Validation

- The repository basename must match `[A-Za-z0-9_.-]+`.
- An existing `<directory>/.git` is an error; nothing is overwritten.
- An existing non-empty directory without `.git` requires `--force`; its
  contents are preserved.
- The directory is created only after identity and transport validation.

## Shims and Changing Directory

A compiled process cannot change its parent shell's working directory. The
binary creates the repository and `--print-path` reports the resolved path; a
sourced shell function performs the optional `cd`.

Fish:

```fish
function gn
    set -l target (command keen gn --print-path $argv)
    or return
    test (count $target) -eq 1; and test -d $target; and cd -- $target
end
```

POSIX sh:

```sh
gn() {
    gn_target=$(command keen gn --print-path "$@") || return
    if [ -n "$gn_target" ] && [ -d "$gn_target" ]; then
        CDPATH='' cd -- "$gn_target" || return
    fi
    unset gn_target
}
```

For POSIX shells, keep the function in a sourced file (for example
`~/.config/sh/gn.sh`) and load it from `~/.profile`:

```sh
[ -f "${XDG_CONFIG_HOME:-$HOME/.config}/sh/gn.sh" ] && . "${XDG_CONFIG_HOME:-$HOME/.config}/sh/gn.sh"
```

## Exit Status

| Code | Meaning |
|---|---|
| `0` | Repository created and origin configured. |
| `1` | Identity, transport, filesystem, init, or remote failure. |
| `2` | Invalid invocation or repository name. |
| `127` | `git` is unavailable. |

## Notes

- The summary reports the account, absolute path, current branch, and remote.
- A remote failure leaves the initialized repository in place and says so.
- Color is used only on a terminal with `NO_COLOR` unset.
