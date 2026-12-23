#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "Usage: bash install.sh [release-tag]"
  echo "Without a tag, installs the most recent published release, including prereleases."
  echo "Installs into GACP_INSTALL_DIR (default: ~/.local/bin)."
}

fail() {
  printf 'error: %s\n' "$*" >&2
  exit 1
}

download() {
  curl --disable --fail --silent --show-error --location \
    --proto '=https' --proto-redir '=https' "$@"
}

main() (
  if [[ "${1:-}" == --help ]]; then
    usage
    return
  fi
  # The release workflow can check an archive before GitHub publishes it.
  if [[ $# -gt 1 && ( $# -ne 3 || "$2" != --from-dir ) ]]; then
    usage >&2
    exit 2
  fi

  local tag_pattern='v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?'
  local tag="${1:-}"
  if [[ $# -eq 0 ]]; then
    local metadata tag_field
    metadata="$(download 'https://api.github.com/repos/alexmarco/gacp/releases?per_page=1')" ||
      fail "Could not look up the latest release. Retry or specify a release tag."
    # The unauthenticated list includes published prereleases and excludes drafts.
    tag_field="\"tag_name\"[[:space:]]*:[[:space:]]*\"($tag_pattern)\""
    [[ "$metadata" =~ $tag_field ]] || fail "Could not find a published release tag."
    tag="${BASH_REMATCH[1]}"
  elif [[ ! "$tag" =~ ^$tag_pattern$ ]]; then
    fail "Expected a release tag, for example v0.1.1."
  fi

  local os arch binary=gacp extension=tar.gz
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    MINGW*|MSYS*)
      os=windows
      binary=gacp.exe
      extension=zip
      ;;
    *) fail "Unsupported operating system. On Windows, run this script in Git Bash." ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) fail "Unsupported architecture. GACP supports amd64 and arm64." ;;
  esac

  local version="${tag#v}"
  local package="gacp_${version}_${os}_${arch}"
  local archive="$package.$extension"
  local install_dir="${GACP_INSTALL_DIR:-$HOME/.local/bin}"
  local source_dir="${3:-}"
  if [[ $# -eq 3 ]]; then
    [[ -d "$source_dir" ]] || fail "Download directory not found: $source_dir"
    [[ -f "$source_dir/$archive" && -f "$source_dir/SHA256SUMS" ]] ||
      fail "Put $archive and SHA256SUMS from $tag in $source_dir."
  fi

  mkdir -p -- "$install_dir"
  install_dir="$(cd -- "$install_dir" && pwd -P)"
  [[ ! -d "$install_dir/$binary" ]] || fail "The destination is a directory: $install_dir/$binary"

  # Stage the executable beside its destination so the final rename stays on one filesystem.
  local staging_dir
  staging_dir="$(mktemp -d "$install_dir/.gacp-install.XXXXXXXX")"
  trap 'rm -f -- "$staging_dir/$archive" "$staging_dir/SHA256SUMS" "$staging_dir/$binary"; rmdir -- "$staging_dir"' EXIT

  if [[ -n "$source_dir" ]]; then
    cp -- "$source_dir/$archive" "$source_dir/SHA256SUMS" "$staging_dir/"
  else
    local release_url="https://github.com/alexmarco/gacp/releases/download/$tag"
    download --output "$staging_dir/$archive" "$release_url/$archive" ||
      fail "Could not download $archive from $tag."
    download --output "$staging_dir/SHA256SUMS" "$release_url/SHA256SUMS" ||
      fail "Could not download SHA256SUMS from $tag."
  fi

  local expected checksum
  if ! expected="$(awk -v archive="$archive" '
      ($2 == archive || $2 == "*" archive) && length($1) == 64 && $1 ~ /^[[:xdigit:]]+$/ {
        digest = tolower($1)
        matches++
      }
      END { if (matches == 1) print digest; else exit 1 }
    ' "$staging_dir/SHA256SUMS")"; then
    fail "SHA256SUMS must contain one SHA-256 digest for $archive."
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    checksum="$(sha256sum < "$staging_dir/$archive")"
  else
    checksum="$(shasum -a 256 < "$staging_dir/$archive")"
  fi
  [[ "${checksum%% *}" == "$expected" ]] || fail "Checksum verification failed for $archive."

  local staged_binary="$staging_dir/$binary"
  if [[ "$os" == windows ]]; then
    unzip -p "$staging_dir/$archive" "$package/$binary" > "$staged_binary"
  else
    tar -xzOf "$staging_dir/$archive" "$package/$binary" > "$staged_binary"
  fi
  chmod +x -- "$staged_binary"

  local installed_version
  if ! installed_version="$("$staged_binary" version)" ||
      [[ "$installed_version" != "gacp $version (protocol "* ]]; then
    fail "The executable in $archive did not report version $version."
  fi

  mv -f -- "$staged_binary" "$install_dir/$binary"
  printf 'Installed %s in %s\n' "$installed_version" "$install_dir/$binary"
  case ":$PATH:" in
    *":$install_dir:"*) ;;
    *) printf 'Add %s to PATH to run gacp by name.\n' "$install_dir" ;;
  esac
)

main "$@"
