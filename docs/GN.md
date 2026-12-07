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
gn <directory>
```

| Option | Meaning |
|---|---|
| `-h, --help` | Show help. |

The target is resolved like Fish's `path resolve`: the path becomes absolute,
symlinks in the existing prefix are resolved, and a not-yet-created suffix is
preserved.

## Identity Resolution

- `gid.account` and `gid.sshHost` are read through
  `git --git-dir=<target>/.git config`, so the caller's repository-local
  configuration is **not** inherited. Global and `includeIf` configuration
  still applies, even though the target repository does not exist yet.
- `gid.account` must be a valid GitHub login and `gid.sshHost` a valid SSH
  host alias.
- The SSH alias must resolve through the local SSH configuration to
  `github.com` or `ssh.github.com`; a `github-*` prefix is not trusted alone.
- The origin is `git@HOST:ACCOUNT/REPOSITORY.git`.
- No identity is pinned into the new repository. Credential and account
  selection remain the job of SSH configuration and GitHub CLI auth
  resolution.

## Validation

- The repository basename must match `[A-Za-z0-9_.-]+`.
- An existing `<directory>/.git` is an error; nothing is overwritten.
- An existing non-empty directory without `.git` is initialized in place, with a note on stderr; its contents are preserved.
- The directory is created only after identity and transport validation.

## Shims and Changing Directory

A compiled process cannot change its parent shell's working directory. The
binary creates and reports the repository; a sourced shell function performs
the optional `cd`. Both forms are equivalent.

Fish:

```fish
function gn
    command keen gn $argv; or return
    if test (count $argv) -eq 1; and not contains -- $argv[1] -h --help
        cd -- $argv[1]
    end
end
```

POSIX sh:

```sh
gn() {
    command keen gn "$@" || return
    if [ "$#" -eq 1 ]; then
        case $1 in
            -h|--help) ;;
            *) CDPATH= cd -- "$1" || return ;;
        esac
    fi
}
```

The shim changes directory only after a successful run with exactly one
non-help argument. Paths are relative to the shell's unchanged directory, so
the `cd` lands in the repository the binary created.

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
