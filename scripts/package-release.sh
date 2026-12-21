#!/usr/bin/env bash
# Builds the gacp client for every release target and packs each build into an
# archive in <outdir>, together with a SHA256SUMS file.
#
# Usage: scripts/package-release.sh <version> <outdir>
#
# <version> has no leading "v", for example 0.1.0 or 0.2.0-alpha.1. It is
# written into the binary as the output of "gacp version". The release workflow
# runs this script, and it can be run by hand to check the archives.
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <version> <outdir>" >&2
  exit 2
fi
version="$1"
outdir="$2"
if ! [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "error: '$version' is not a semantic version without the leading v, for example 0.1.0" >&2
  exit 2
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$outdir"
outdir="$(cd "$outdir" && pwd)"
stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  name="gacp_${version}_${os}_${arch}"
  binary="gacp"
  if [ "$os" = windows ]; then
    binary="gacp.exe"
  fi

  echo "==> $name"
  mkdir -p "$stage/$name"
  (cd "$root" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-s -w -X github.com/alexmarco/gacp/internal/cli.Version=${version}" \
    -o "$stage/$name/$binary" ./cmd/gacp)
  # The archive must carry the execute bit whatever file system built it.
  chmod 755 "$stage/$name/$binary"
  cp "$root/README.md" "$stage/$name/"

  if [ "$os" = windows ]; then
    (cd "$stage" && python3 -m zipfile -c "$outdir/$name.zip" "$name")
  else
    tar -czf "$outdir/$name.tar.gz" -C "$stage" "$name"
  fi
done

(cd "$outdir" && sha256sum "gacp_${version}_"* > SHA256SUMS)
echo "==> $(wc -l < "$outdir/SHA256SUMS") archives and SHA256SUMS in $outdir"
