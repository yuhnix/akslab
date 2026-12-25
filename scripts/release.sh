#!/usr/bin/env bash
# Builds reproducible Linux archives with checksums. Other platforms follow once
# they are tested (ADR-008).
set -euo pipefail
cd "$(dirname "$0")/.."
version=${VERSION:?set VERSION}
epoch=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || echo 0)}
rm -rf dist
mkdir dist
for arch in amd64 arm64; do
  name="akslab_${version}_linux_${arch}"
  mkdir "dist/$name"
  CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -buildvcs=false \
    -ldflags "-s -w -buildid= -X github.com/yuhnix/akslab/internal/version.Version=$version" \
    -o "dist/$name/akslab" ./cmd/akslab
  cp LICENSE NOTICE.md README.md CHANGELOG.md "dist/$name/"
  tar -C dist --sort=name --owner=0 --group=0 --numeric-owner --mode=go=rX,u+rw --mtime="@$epoch" -cf - "$name" | gzip -n >"dist/$name.tar.gz"
  rm -r "dist/$name"
done
cd dist
sha256sum -- *.tar.gz >SHA256SUMS
cat SHA256SUMS
