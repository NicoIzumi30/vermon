#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(
 cd VERMON-Agent-v1.0/vermon-agent-v1
 for arch in amd64 arm64; do
  GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags='-s -w' -o vermon-agent-"$arch" .
 done
 sha256sum *.sh *.go vermon-agent-amd64 vermon-agent-arm64 vermon-agent.service README.md >SHA256SUMS
 sha256sum --check --quiet SHA256SUMS
 cd ..
 zip -q -FS ../VERMON-Agent-v1.1.zip vermon-agent-v1/{*.go,*.sh,*.service,README.md,SHA256SUMS,vermon-agent-amd64,vermon-agent-arm64}
)
unzip -tq VERMON-Agent-v1.1.zip
sha256sum VERMON-Agent-v1.1.zip > VERMON-Agent-v1.1.zip.sha256
npm run build
go test ./...
go vet ./...
node --test tests/*.cjs
for file in install-vps.sh scripts/*.sh VERMON-Agent-v1.0/vermon-agent-v1/*.sh; do bash -n "$file"; done
for arch in amd64 arm64; do
 binary=vermon-ui
 if [[ $arch == arm64 ]]; then binary=vermon-ui-arm64; fi
 GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags='-s -w' -o "$binary" .
 sha256sum "$binary" > "$binary.sha256"
done
