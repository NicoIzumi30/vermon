#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
dest=$work/VERMON-Central
mkdir "$dest"
cp scripts/install-central.sh vermon.service schema.sql "$dest/"
for arch in amd64 arm64;do
 GOOS=linux GOARCH=$arch CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$dest/vermon-$arch" .
done
(cd "$dest";sha256sum install-central.sh vermon.service schema.sql vermon-amd64 vermon-arm64 > SHA256SUMS;sha256sum -c SHA256SUMS)
tar -C "$work" -czf VERMON-Central.tar.gz VERMON-Central
sha256sum VERMON-Central.tar.gz > VERMON-Central.tar.gz.sha256
