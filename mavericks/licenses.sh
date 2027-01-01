#!/bin/sh
# Prints the licences of everything compiled into the program.
set -eu
cd "$(dirname "$0")"
echo "WireGuard for Mavericks"
echo
cat ../COPYING
printf '\n\n==== The Go standard library ====\n\n'
cat "$(GOTOOLCHAIN=go1.27.5 go env GOROOT)/LICENSE"
GOOS=darwin GOARCH=amd64 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u |
while read -r path dir; do
	printf '\n\n==== %s ====\n\n' "$path"
	cat "$dir/LICENSE"
done
