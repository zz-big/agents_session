#!/bin/sh
# Prints the license texts of everything compiled into the app, for the bundle.
set -eu

cd "$(dirname "$0")/.."
host=$(go env GOHOSTOS)
if [ "$host" = windows ]; then PATH="/usr/bin:/bin:$PATH"; export PATH; fi

print() {
	dir=$2
	if [ "$host" = windows ]; then dir=$(cygpath -u "$dir"); fi
	texts=$(find "$dir" -maxdepth 1 -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'patents*' \) | sort)
	[ -n "$texts" ] || { echo "no license text: $1" >&2; exit 1; }
	printf '\n==== %s ====\n\n' "$1"
	printf '%s\n' "$texts" | while IFS= read -r text; do cat "$text"; echo; done
}

cat THIRD_PARTY_NOTICES.md
print "Go $(go env GOVERSION)" "$(go env GOROOT)"

if [ "$host" = windows ]; then
	modules=$(CGO_ENABLED=0 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/asx-app ./cmd/asx | tr -d '\r' | sort -u)
	packages=$(MSYS2_ARG_CONV_EXCL='*' cmd.exe /c npm.cmd --prefix frontend ls --omit=dev --all --parseable | tr -d '\r' | tail -n +2 | sort -u)
elif [ "$host" = linux ]; then
	modules=$(CGO_ENABLED=0 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/asx | sort -u)
	packages=
else
	modules=$(for arch in arm64 amd64; do
		GOARCH=$arch CGO_ENABLED=1 go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}|{{.Dir}}{{end}}{{end}}' ./cmd/asx-app ./cmd/asx
	done | sort -u)
	packages=$(npm --prefix frontend ls --omit=dev --all --parseable | tail -n +2 | sort -u)
fi

printf '%s\n' "$modules" | while IFS='|' read -r name dir; do print "$name" "$dir"; done
if [ -n "$packages" ]; then
	printf '%s\n' "$packages" | while IFS= read -r dir; do
		if [ "$host" = windows ]; then dir=$(cygpath -u "$dir"); fi
		print "${dir##*node_modules/}" "$dir"
	done
fi
