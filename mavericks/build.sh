#!/bin/sh
# Cross-compiles wg-mavericks for OS X 10.9 on any machine with Go 1.27.5.
set -eu
cd "$(dirname "$0")"
GOTOOLCHAIN=go1.27.5
export GOTOOLCHAIN
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go run tools/mkoverlay.go "$(go env GOROOT)" "$tmp"
mkdir -p build
GOOS=darwin GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 \
	go build -trimpath -overlay "$tmp/overlay.json" -ldflags "-w -X main.version=$(cat VERSION) -macos=10.9 -macsdk=10.9" -o build/wg-mavericks .
go run tools/checkmacho.go build/wg-mavericks symbols-10.9.txt
