#!/bin/sh
set -eu

repo=__REPO__
version=${ASX_VERSION:-__VERSION__}
base=${ASX_DOWNLOAD:-https://github.com/$repo/releases/download/v$version}

fail() { echo "asx install: $*" >&2; exit 1; }

case $version in _*_) fail "run the install.sh attached to a release" ;; esac
command -v curl >/dev/null 2>&1 || fail "curl is required"

tmp=$(mktemp -d "${TMPDIR:-/tmp}/asx-install.XXXXXX")
mount=""
cleanup() {
	if [ -n "$mount" ]; then hdiutil detach -quiet "$mount" || hdiutil detach -quiet -force "$mount" || true; fi
	rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

fetch() {
	curl -fsSL --retry 3 -o "$tmp/$1" "$base/$1" || fail "could not download $base/$1"
	curl -fsSL --retry 3 -o "$tmp/$1.sha256" "$base/$1.sha256" || fail "could not download $base/$1.sha256"
	if command -v sha256sum >/dev/null 2>&1; then sum="sha256sum -c"; else sum="shasum -a 256 -c"; fi
	(cd "$tmp" && $sum "$1.sha256" >/dev/null 2>&1) || fail "checksum mismatch for $1"
}

on_path() {
	case ":$PATH:" in *":$1:"*) ;; *) echo "add $1 to your PATH to use the asx command" ;; esac
}

install_linux() {
	case $(uname -m) in
	x86_64 | amd64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) fail "no Linux build for $(uname -m)" ;;
	esac
	name=asx-$version-linux-$arch
	fetch "$name.tar.gz"
	tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
	bin=$HOME/.local/bin
	skill=$HOME/.agents/skills/asx
	mkdir -p "$bin" "$skill"
	cp "$tmp/$name/asx" "$bin/.asx.new"
	chmod 0755 "$bin/.asx.new"
	mv -f "$bin/.asx.new" "$bin/asx"
	cp "$tmp/$name/SKILL.md" "$skill/SKILL.md"
	claude=$HOME/.claude/skills/asx
	if [ -L "$claude" ] && [ "$(readlink "$claude")" = "$skill" ]; then
		:
	elif [ -e "$claude" ] || [ -L "$claude" ]; then
		echo "left $claude alone: it is not a link asx made"
	elif [ -d "$HOME/.claude" ]; then
		mkdir -p "$HOME/.claude/skills"
		ln -s "$skill" "$claude"
	fi
	echo "installed asx $version to $bin/asx"
	on_path "$bin"
	echo "next: asx projects add <folder>, then asx capture --watch"
}

link_command() {
	bin=$HOME/.local/bin
	link=$bin/asx
	if [ -L "$link" ]; then
		current=$(readlink "$link")
		if [ "$current" = "$1" ]; then
			on_path "$bin"
			return
		fi
		case $current in
		/*.app/Contents/MacOS/asx)
			if [ ! -e "$current" ]; then
				ln -sfn "$1" "$link"
				echo "linked $link to the new app"
				on_path "$bin"
				return
			fi
			;;
		esac
		echo "left $link alone: it points to $current"
	elif [ -e "$link" ]; then
		echo "left $link alone: it is not a link asx made"
	else
		mkdir -p "$bin"
		ln -s "$1" "$link"
		echo "linked the asx command at $link"
		on_path "$bin"
	fi
}

install_macos() {
	name=asx-$version.dmg
	if [ -n "${ASX_APP_DIR:-}" ]; then
		apps=$ASX_APP_DIR
	elif [ -d /Applications/asx.app ] && [ ! -d "$HOME/Applications/asx.app" ]; then
		apps=/Applications
	else
		apps=$HOME/Applications
	fi
	given=$apps/asx.app
	mkdir -p "$apps"
	apps=$(cd "$apps" && pwd -P)
	app=$apps/asx.app
	for path in "$app" "$given"; do
		if pgrep -qf "$path/Contents/MacOS/asx-app"; then fail "asx is running; quit it from the menu bar first"; fi
	done
	fetch "$name"
	mount=$tmp/mount
	mkdir "$mount"
	hdiutil attach -quiet -nobrowse -readonly -mountpoint "$mount" "$tmp/$name" || { mount=""; fail "could not open $name"; }
	rm -rf "$app.new"
	ditto "$mount/asx.app" "$app.new"
	rm -rf "$app"
	mv "$app.new" "$app"
	echo "installed asx $version to $app"
	link_command "$app/Contents/MacOS/asx"
	echo "next: open $app, choose project folders and install the skill from Settings"
}

case $(uname -s) in
Linux) install_linux ;;
Darwin) install_macos ;;
*) fail "no build for $(uname -s); on Windows run install.ps1" ;;
esac
