#!/bin/sh
# Prints the license texts of everything compiled into the app, for the bundle.
set -eu

cd "$(dirname "$0")/.."

print() {
	texts=$(find "$2" -maxdepth 1 -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) | sort)
	[ -n "$texts" ] || { echo "no license text: $1" >&2; exit 1; }
	printf '\n==== %s ====\n\n' "$1"
	printf '%s\n' "$texts" | while IFS= read -r text; do cat "$text"; echo; done
}

cat THIRD_PARTY_NOTICES.md
print "Go $(go env GOVERSION)" "$(go env GOROOT)"

modules=$(for arch in arm64 amd64; do
	GOARCH=$arch CGO_ENABLED=1 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/asx-app ./cmd/asx
done | sort -u)
packages=$(npm --prefix frontend ls --omit=dev --all --parseable | tail -n +2 | sort -u)

printf '%s\n' "$modules" | while IFS='|' read -r name dir; do print "$name" "$dir"; done
printf '%s\n' "$packages" | while IFS= read -r dir; do print "${dir##*node_modules/}" "$dir"; done
