# `Keen`

Keen is a quiet, read-only workspace-orientation and repository-investigation CLI. It recursively discovers Git repositories beneath the current working directory and provides progressively deeper information about them.

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/divijg19/Keen/main/install.sh | bash
```

Or install a specific version with Go:

```bash
go install github.com/divijg19/Keen/cmd/keen@latest
```

## Usage

```bash
keen              # Canonical grouped report (clean before dirty)
keen -r           # Rich columnar report adapting to terminal width
keen -i           # Interactive repository investigation
```

The identity and cloning applets are available through the same entrypoint:

```bash
keen gid                    # Git identity, signing, remotes, and configuration origins
keen gid account            # Resolve the GitHub profile for this directory
keen gid use PROFILE        # Map this directory to a profile
keen gid remotes            # Validate GitHub remote transports
keen gcl OWNER REPO         # Clone using the configured GitHub identity
keen gcl LINK              # Clone a full link (https://, ssh://, git@host:path)
keen gn DIRECTORY           # Initialize a repository with the configured identity
```

The installer creates `gid`, `gcl`, and `gn` entrypoints linked to the
multicall `keen` binary; it can also link a subset (`--applet`, `--all-applets`,
`--no-applets`) or prompt for a selection. The `keen <applet>` forms are always
available, and every applet accepts `-version`/`--version`. `gid` never prints
credentials; its only write is `gid use`, which manages a path mapping on
request. See the [gid guide](docs/GID.md), [gcl guide](docs/GCL.md),
and [gn guide](docs/GN.md).

## Modes

| Mode | Description |
|------|-------------|
| `keen` | Grouped report with CLEAN/DIRTY section headings |
| `keen --compact` | One-line per repository with per-row `[clean]`/`[dirty]` tags |
| `keen -r` | Rich columnar table with width-aware tiers |
| `keen -i` | Interactive investigation across five surfaces (List → Detail → History → Commit → Files) |

## Selection

```bash
keen --clean          # Clean repositories only
keen --dirty          # Dirty repositories only
keen --recent 7d      # Commits within duration (s, m, h, d, w)
```

## Example

```text
===KEEN===

2 repositories, 1 clean, 1 dirty

    CLEAN
    api             (main → origin/main) ↑0 ↓0 | a1b2c3d initial commit | 2 hours ago

    DIRTY
    web             (dev) ↑– ↓– | e4f5g6h work in progress | 3 days ago
```

## Documentation

- [Usage Guide](docs/USAGE.md) — CLI flags, filtering, duration syntax
- [Interactive Guide](docs/INTERACTIVE.md) — Five surfaces, navigation, keymaps
- [Output Guide](docs/OUTPUT.md) — Renderer formats, responsive behavior
- [gid Guide](docs/GID.md) — Identity diagnostics, transport policy, exit status
- [gcl Guide](docs/GCL.md) — Account-aware cloning, host resolution, exit status
- [gn Guide](docs/GN.md) — Repository initialization, identity resolution, shell shims

## License

MIT
