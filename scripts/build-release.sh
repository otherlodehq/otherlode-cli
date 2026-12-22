#!/usr/bin/env bash
# Builds the release archives and SHA256SUMS into an empty folder:
#
#   scripts/build-release.sh FOLDER
#
# The same commit and Go release give the same bytes. Needs go, zip and GNU tar.
set -euo pipefail

out=${1:?usage: scripts/build-release.sh FOLDER}
mkdir -p "$out"
out=$(cd "$out" && pwd)
[ -z "$(ls -A "$out")" ] || { echo "build-release.sh: $out is not empty" >&2; exit 1; }
cd "$(git rev-parse --show-toplevel)"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
stamp=$(TZ=UTC0 git log -1 --format=%cd --date=format-local:%Y%m%d%H%M.%S)
export CGO_ENABLED=0 GOFLAGS='' TZ=UTC0

for os in linux darwin windows; do
  for arch in amd64 arm64; do
    name="otherlode_${os}_${arch}"
    binary=otherlode
    [ "$os" != windows ] || binary=otherlode.exe
    mkdir "$work/$name"
    GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$work/$name/$binary" ./cmd/otherlode
    cp LICENSE "$work/$name/"
    chmod 755 "$work/$name/$binary"
    chmod 644 "$work/$name/LICENSE"
    touch -t "$stamp" "$work/$name"/*
    if [ "$os" = windows ]; then
      (cd "$work/$name" && zip -q -X "$out/$name.zip" LICENSE "$binary")
    else
      tar -C "$work/$name" --format=ustar --owner=0 --group=0 --numeric-owner -cf - LICENSE "$binary" | gzip -n >"$out/$name.tar.gz"
    fi
  done
done
cd "$out"
sha256sum otherlode_* >SHA256SUMS
