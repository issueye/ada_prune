#!/usr/bin/env bash
# Cross-compiles release binaries into dist/. Usage: scripts/build.sh [version]
#
#   adaprune-<version>-windows-<arch>.exe        desktop app (GUI, icon embedded)
#   prune-server-<version>-<os>-<arch>[.exe]     headless service
#
# The desktop UI is only built for Windows: that is the platform it is
# tested on. The headless service is pure Go and ships everywhere.
# Binaries are unsigned; the release workflow publishes SHA256SUMS.txt.
set -euo pipefail
cd "$(dirname "$0")/.."

version="${1:-$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' mygo.json | head -1)}"
commit="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
module="github.com/issueye/ada_prune"
ldflags="-s -w -X $module/internal/version.Version=$version -X $module/internal/version.Commit=$commit"

mkdir -p dist
export CGO_ENABLED=0

for arch in amd64 arm64; do
  echo "desktop windows/$arch"
  syso="cmd/prune-desktop/prune_windows_$arch.syso"
  go run ./tools/genicon -syso "$arch" -o "$syso"
  trap 'rm -f "$syso"' EXIT
  GOOS=windows GOARCH="$arch" go build -trimpath -tags mygo_noinspector \
    -ldflags "$ldflags -H=windowsgui" \
    -o "dist/adaprune-$version-windows-$arch.exe" ./cmd/prune-desktop
  rm -f "$syso"
  trap - EXIT
done

for target in windows/amd64 windows/arm64 linux/amd64 linux/arm64 darwin/amd64 darwin/arm64; do
  os="${target%/*}" arch="${target#*/}"
  ext=""; [ "$os" = windows ] && ext=".exe"
  echo "server $os/$arch"
  GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$ldflags" \
    -o "dist/prune-server-$version-$os-$arch$ext" ./cmd/prune-server
done

go list -m all > dist/modules.txt
echo "dist/ ready (version $version, commit $commit, unsigned)"
