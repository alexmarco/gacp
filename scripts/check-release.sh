#!/usr/bin/env bash
# Checks the archives that scripts/package-release.sh wrote to <dir>: every
# target is there, the sums match, no binary was built from a modified working
# tree, the binaries of the tarballs are executable and, on Linux amd64, the
# packed binary runs and reports the version.
#
# Usage: scripts/check-release.sh <version> <dir>
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <version> <dir>" >&2
  exit 2
fi
version="$1"
dir="$2"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

(cd "$dir" && sha256sum -c SHA256SUMS)

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  name="gacp_${version}_${target%/*}_${target#*/}"
  extension="tar.gz"
  if [ "${target%/*}" = windows ]; then
    extension="zip"
  fi
  if [ ! -f "$dir/$name.$extension" ]; then
    echo "error: $dir/$name.$extension is missing" >&2
    exit 1
  fi
done

# Go records in every binary whether the tree was clean when it was built. A
# release must come from a clean one, so a stray file, such as an archive in a
# directory that is not ignored, shows up here.
for archive in "$dir"/gacp_"${version}"_*; do
  case "$archive" in
    *.zip)
      python3 -m zipfile -e "$archive" "$work"
      binary="$(basename "$archive" .zip)/gacp.exe"
      ;;
    *)
      tar -xzf "$archive" -C "$work"
      binary="$(basename "$archive" .tar.gz)/gacp"
      ;;
  esac
  if ! go version -m "$work/$binary" | grep -q 'vcs.modified=false'; then
    echo "error: $binary was built from a modified working tree or without version control data" >&2
    exit 1
  fi
done

for archive in "$dir"/*.tar.gz; do
  mode="$(tar -tvzf "$archive" | awk '$NF ~ /\/gacp$/ {print $1}')"
  case "$mode" in
    -rwx*) ;;
    *)
      echo "error: $archive: the binary is not executable (mode '$mode')" >&2
      exit 1
      ;;
  esac
done

if [ "$(go env GOOS)/$(go env GOARCH)" = linux/amd64 ]; then
  name="gacp_${version}_linux_amd64"
  "$work/$name/gacp" version | tee /dev/stderr | grep -F "gacp ${version} (protocol" > /dev/null
fi

echo "==> the archives in $dir are correct"
