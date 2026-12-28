#!/usr/bin/env bash
# Builds reproducible archives with checksums for the supported platforms (ADR-008).
set -euo pipefail
cd "$(dirname "$0")/.."
version=${VERSION:?set VERSION}
epoch=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || echo 0)}
rm -rf dist
mkdir dist
for target in linux/amd64 linux/arm64 darwin/arm64; do
  os=${target%/*} arch=${target#*/}
  name="akslab_${version}_${os/darwin/macos}_${arch}"
  mkdir "dist/$name"
  # Keep the build ID: without it a macOS program has no UUID, and macOS 26 refuses it.
  CGO_ENABLED=0 GOOS=$os GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X github.com/yuhnix/akslab/internal/version.Version=$version" \
    -o "dist/$name/akslab" ./cmd/akslab
  cp LICENSE NOTICE.md README.md CHANGELOG.md "dist/$name/"
  tar -C dist --sort=name --owner=0 --group=0 --numeric-owner --mode=go=rX,u+rw --mtime="@$epoch" -cf - "$name" | gzip -n >"dist/$name.tar.gz"
  rm -r "dist/$name"
done
cd dist
sha256sum -- *.tar.gz >SHA256SUMS
cat SHA256SUMS
