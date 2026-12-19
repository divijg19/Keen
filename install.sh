#!/usr/bin/env bash
# Keen installer — downloads a verified release binary and installs it.
#
# Usage:
#   ./install.sh [--version vX.Y.Z] [--bin-dir DIR]
#
# Examples:
#   ./install.sh
#   ./install.sh --version v0.12.0 --bin-dir ~/.local/bin
#
# Environment overrides (repository, hosting, and version resolution):
#   KEEN_INSTALL_REPO            GitHub repository. Defaults to divijg19/Keen.
#   KEEN_INSTALL_BASE_URL        Release download base URL. Defaults to the
#                               repository's releases/download endpoint.
#   KEEN_INSTALL_LATEST_API_URL  API endpoint for latest-release resolution.
#   KEEN_INSTALL_LATEST_TAG      Use this tag instead of resolving latest.
#
# The installer never executes downloaded content before verification: the
# binary's SHA-256 is checked against the release checksums.txt first, and
# the installed binary must report the requested version afterwards.
set -euo pipefail

REPO="${KEEN_INSTALL_REPO:-divijg19/Keen}"
BASE_URL="${KEEN_INSTALL_BASE_URL:-https://github.com/${REPO}/releases/download}"
LATEST_API_URL="${KEEN_INSTALL_LATEST_API_URL:-https://api.github.com/repos/${REPO}/releases/latest}"
BIN_DIR="${HOME}/.local/bin"
VERSION=""

# The applet list is the single source for the picker, linking, verification,
# and summary. Keep descriptions parallel to it.
APPLETS=(gid gcl gn)
APPLET_DESCRIPTIONS=(
  "Git identity diagnostics"
  "Account-aware GitHub clone"
  "Repository initialization"
)
SELECTED_APPLETS=()
ALL_APPLETS=0
NO_APPLETS=0

usage() {
  cat <<'EOF'
Install Keen from a GitHub release.

Usage:
  ./install.sh [--version vX.Y.Z] [--bin-dir DIR]
               [--applet NAME]... [--all-applets | --no-applets]

Options:
  --version TAG              Install a specific release tag. Defaults to the latest release.
  --bin-dir DIR              Install the keen binary into DIR. Defaults to ~/.local/bin.
  --applet NAME              Link one applet entrypoint (gid, gcl, gn); repeatable.
  --all-applets              Link every applet entrypoint.
  --no-applets               Do not link applet entrypoints.
  -h, --help                 Show this help text.

Release assets are single verified binaries:
  keen_<version>_<os>_<arch>

The installer verifies the downloaded binary against the release
checksums.txt file before installing it, then creates the selected applet
entrypoints. With no applet option it prompts when a terminal is available;
otherwise it links every applet.
EOF
}

detect_os() {
  case "$(uname -s)" in
    Linux) echo "linux" ;;
    Darwin) echo "darwin" ;;
    *)
      echo "unsupported operating system: $(uname -s)" >&2
      exit 1
      ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)
      echo "unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac
}

resolve_version() {
  if [[ -n "${VERSION}" ]]; then
    echo "${VERSION}"
    return
  fi

  if [[ -n "${KEEN_INSTALL_LATEST_TAG:-}" ]]; then
    echo "${KEEN_INSTALL_LATEST_TAG}"
    return
  fi

  local tag
  tag="$(curl -fsSL "${LATEST_API_URL}" 2>/dev/null | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1)"
  if [[ -z "${tag}" ]]; then
    # Unauthenticated API quota is small and shared (NATs, CI runners), so
    # fall back to the release page redirect, which needs no API calls.
    tag="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" 2>/dev/null | sed 's#.*/tag/##')"
  fi
  if [[ -z "${tag}" || "${tag}" == "latest" ]]; then
    echo "failed to resolve the latest Keen release tag" >&2
    exit 1
  fi
  echo "${tag}"
}

asset_name_for() {
  local version="$1"
  local os_name="$2"
  local arch="$3"
  echo "keen_${version}_${os_name}_${arch}"
}

asset_url_for() {
  local version="$1"
  local os_name="$2"
  local arch="$3"
  local asset_name
  asset_name="$(asset_name_for "${version}" "${os_name}" "${arch}")"
  echo "${BASE_URL}/${version}/${asset_name}"
}

checksums_url_for() {
  local version="$1"
  echo "${BASE_URL}/${version}/checksums.txt"
}

require_value() {
  local option="$1"
  local value="${2:-}"
  if [[ -z "${value}" || "${value}" == --* ]]; then
    echo "${option} requires a value" >&2
    usage >&2
    exit 1
  fi
}

verify_checksum() {
  local binary_path="$1"
  local asset_name="$2"
  local checksums_path="$3"
  local expected actual

  expected="$(awk -v asset="${asset_name}" '$2 == asset { print $1 }' "${checksums_path}")"
  if [[ -z "${expected}" ]]; then
    echo "checksums.txt did not contain ${asset_name}" >&2
    exit 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    printf '%s  %s\n' "${expected}" "${binary_path}" | sha256sum -c - >/dev/null
    return
  fi

  if command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "${binary_path}" | awk '{ print $1 }')"
    if [[ "${actual}" != "${expected}" ]]; then
      echo "checksum mismatch for ${asset_name}" >&2
      exit 1
    fi
    return
  fi

  echo "cannot verify checksum: sha256sum or shasum is required" >&2
  exit 1
}

install_binary() {
  local source_bin="$1"
  mkdir -p "${BIN_DIR}"
  if command -v install >/dev/null 2>&1; then
    install -m 0755 "${source_bin}" "${BIN_DIR}/keen"
  else
    cp "${source_bin}" "${BIN_DIR}/keen"
    chmod 0755 "${BIN_DIR}/keen"
  fi
}

verify_installed_version() {
  local version="$1"
  local reported
  reported="$("${BIN_DIR}/keen" -version)"
  if [[ "${reported}" != "keen ${version}" ]]; then
    echo "installed binary reports '${reported}', want 'keen ${version}'" >&2
    exit 1
  fi
}

valid_applet() {
  local candidate="$1" applet
  for applet in "${APPLETS[@]}"; do
    [[ $applet == "$candidate" ]] && return 0
  done
  return 1
}

# select_applets resolves the explicit flags or prompts on the controlling
# terminal. Non-interactive installs keep the historical "all applets" default.
select_applets() {
  if (( ALL_APPLETS )); then
    SELECTED_APPLETS=("${APPLETS[@]}")
    return 0
  fi
  if (( NO_APPLETS )); then
    SELECTED_APPLETS=()
    return 0
  fi
  if (( ${#SELECTED_APPLETS[@]} > 0 )); then
    return 0
  fi
  if [[ ! -r /dev/tty ]]; then
    SELECTED_APPLETS=("${APPLETS[@]}")
    return 0
  fi

  local answer index
  while true; do
    printf '\nApplet entrypoints:\n'
    for index in "${!APPLETS[@]}"; do
      printf '  %d) %-4s %s\n' "$((index + 1))" "${APPLETS[$index]}" "${APPLET_DESCRIPTIONS[$index]}"
    done
    printf 'Select [1 2 3] (all): '
    read -r answer < /dev/tty || answer=""
    if apply_applet_selection "$answer"; then
      return 0
    fi
    printf 'Enter numbers or names (1-3, gid, gcl, gn), all, or none.\n' >&2
  done
}

# apply_applet_selection parses the prompt answer (numbers or names, space or
# comma separated). Empty means all; "all" and "none" are accepted literally.
# Kept separate from the prompt so the grammar is testable without a terminal.
apply_applet_selection() {
  local answer="$1" token saw_token=0
  answer="${answer//,/ }"
  SELECTED_APPLETS=()
  for token in $answer; do
    case "$token" in
      all)
        SELECTED_APPLETS=("${APPLETS[@]}")
        return 0
        ;;
      none)
        return 0
        ;;
      1|gid) token=gid ;;
      2|gcl) token=gcl ;;
      3|gn) token=gn ;;
      *)
        echo "unknown applet selection: $token" >&2
        return 1
        ;;
    esac
    saw_token=1
    if [[ " ${SELECTED_APPLETS[*]:-} " != *" $token "* ]]; then
      SELECTED_APPLETS+=("$token")
    fi
  done
  if (( saw_token == 0 )); then
    SELECTED_APPLETS=("${APPLETS[@]}")
  fi
}

# install_applets creates the direct invocation names for multicall applets.
# A symlink is preferred (one binary), then a hardlink, then a copy for
# filesystems that support neither.
install_applets() {
  local applet target backup
  for applet in "$@"; do
    target="${BIN_DIR}/${applet}"
    if [[ -L $target ]]; then
      if [[ $(readlink -- "$target") == keen ]]; then
        rm -f -- "$target"
      else
        backup="${target}.bak.$(date +%Y%m%d%H%M%S).$$"
        mv -- "$target" "$backup"
        echo "Backed up ${target} to ${backup}"
      fi
    elif [[ -e $target ]]; then
      if cmp -s -- "${BIN_DIR}/keen" "$target"; then
        rm -f -- "$target"
      else
        backup="${target}.bak.$(date +%Y%m%d%H%M%S).$$"
        mv -- "$target" "$backup"
        echo "Backed up ${target} to ${backup}"
      fi
    fi
    if ln -s keen "$target" 2>/dev/null; then
      echo "Linked ${target} -> keen"
      continue
    fi
    if ln "${BIN_DIR}/keen" "$target" 2>/dev/null; then
      echo "Linked ${target} -> ${BIN_DIR}/keen"
      continue
    fi
    cp "${BIN_DIR}/keen" "$target"
    chmod 0755 "$target"
    echo "Copied ${target}"
  done
}

# verify_applets proves the entrypoints actually execute as their applets.
verify_applets() {
  local applet
  for applet in "$@"; do
    "${BIN_DIR}/${applet}" --help >/dev/null
  done
}

path_hint() {
  case ":${PATH}:" in
    *":${BIN_DIR}:"*) return 0 ;;
  esac

  echo "Add ${BIN_DIR} to your PATH:"
  echo "  export PATH=\"${BIN_DIR}:\$PATH\""
}

main() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --version)
        require_value "$1" "${2:-}"
        VERSION="$2"
        shift 2
        ;;
      --bin-dir)
        require_value "$1" "${2:-}"
        BIN_DIR="$2"
        shift 2
        ;;
      --applet)
        require_value "$1" "${2:-}"
        if ! valid_applet "$2"; then
          echo "unknown applet: $2 (expected: ${APPLETS[*]})" >&2
          exit 1
        fi
        if (( ALL_APPLETS || NO_APPLETS )); then
          echo "--applet cannot be combined with --all-applets or --no-applets" >&2
          exit 1
        fi
        if [[ " ${SELECTED_APPLETS[*]:-} " != *" $2 "* ]]; then
          SELECTED_APPLETS+=("$2")
        fi
        shift 2
        ;;
      --all-applets)
        if (( NO_APPLETS )) || (( ${#SELECTED_APPLETS[@]} > 0 )); then
          echo "--all-applets cannot be combined with --no-applets or --applet" >&2
          exit 1
        fi
        ALL_APPLETS=1
        shift
        ;;
      --no-applets)
        if (( ALL_APPLETS )) || (( ${#SELECTED_APPLETS[@]} > 0 )); then
          echo "--no-applets cannot be combined with --all-applets or --applet" >&2
          exit 1
        fi
        NO_APPLETS=1
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        echo "unknown argument: $1" >&2
        usage >&2
        exit 1
        ;;
    esac
  done

  select_applets || exit 1

  local os_name arch version asset_name asset_url checksums_url tmp_dir binary_path checksums_path
  os_name="$(detect_os)"
  arch="$(detect_arch)"
  version="$(resolve_version)"
  asset_name="$(asset_name_for "${version}" "${os_name}" "${arch}")"
  asset_url="$(asset_url_for "${version}" "${os_name}" "${arch}")"
  checksums_url="$(checksums_url_for "${version}")"
  tmp_dir="$(mktemp -d)"
  binary_path="${tmp_dir}/${asset_name}"
  checksums_path="${tmp_dir}/checksums.txt"
  trap 'rm -rf "${tmp_dir:-}"' EXIT

  echo "Installing Keen ${version} for ${os_name}/${arch}..."
  curl -fsSL "${asset_url}" -o "${binary_path}"
  curl -fsSL "${checksums_url}" -o "${checksums_path}"
  verify_checksum "${binary_path}" "${asset_name}" "${checksums_path}"
  install_binary "${binary_path}"
  verify_installed_version "${version}"
  if (( ${#SELECTED_APPLETS[@]} > 0 )); then
    install_applets "${SELECTED_APPLETS[@]}"
    verify_applets "${SELECTED_APPLETS[@]}"
  fi
  echo "Verified: ${asset_name}"
  echo "Installed: ${BIN_DIR}/keen"
  if (( ${#SELECTED_APPLETS[@]} > 0 )); then
    local applet applet_paths=""
    for applet in "${SELECTED_APPLETS[@]}"; do
      applet_paths+="${BIN_DIR}/${applet} "
    done
    echo "Applets:   ${applet_paths% }"
  else
    echo "Applets:   none"
  fi

  path_hint || true
}

# Run main when executed — as a file or through a curl pipe — but not when
# sourced. `return` outside a function succeeds only when sourced, so this
# discriminates all four cases: ./install.sh, bash install.sh, curl | bash,
# and source install.sh. (A BASH_SOURCE comparison cannot see the piped
# case: the array is empty when the program arrives on stdin.)
if (return 0 2>/dev/null); then
  : "sourced into a shell; main not invoked"
else
  main "$@"
fi
