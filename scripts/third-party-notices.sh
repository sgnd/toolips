#!/bin/sh
# Write THIRD_PARTY_NOTICES.md: every Go module built into the toolips
# binary on Linux, macOS and Windows, with the licence text read from the
# module's own LICENSE (and NOTICE) file at the version go.mod pins, and
# the licence of Go itself. Run it after a change to go.mod; the test
# TestNoticesNameEveryModule fails when the file misses a module.
# Usage: sh scripts/third-party-notices.sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for os in linux darwin windows; do
	GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}' ./cmd/toolips
done | sort -u >"$work/mods"

# licence FILE: the SPDX name of the licence text in FILE.
licence() {
	if grep -q "MIT and Apache" "$1"; then
		echo "MIT and Apache-2.0"
	elif grep -q "Apache License" "$1"; then
		echo "Apache-2.0"
	elif grep -q "Permission is hereby granted, free of charge" "$1"; then
		echo "MIT"
	elif grep -q "Neither the name" "$1"; then
		echo "BSD-3-Clause"
	else
		echo "unknown: read it" >&2
		exit 1
	fi
}

out=$work/notices.md
{
	echo "# Third-party notices"
	echo
	echo "The toolips binary is built from the Go modules below and the Go standard"
	echo "library. Each keeps its own licence; the text of each follows, read from"
	echo "the module's LICENSE (and NOTICE) file at the version go.mod pins."
	echo "\`sh scripts/third-party-notices.sh\` writes this file again."
	echo
	echo "| Module | Version | Licence |"
	echo "|---|---|---|"
	echo "| Go standard library | $(go env GOVERSION) | $(licence "$(go env GOROOT)/LICENSE") |"
	while read -r path version; do
		dir=$(go list -m -f '{{.Dir}}' "$path")
		file=$(ls "$dir" | grep -E '^(LICENSE|LICENSE\.txt|LICENSE\.md|COPYING)$' | head -n 1)
		[ -n "$file" ] || { echo "no licence file in $path" >&2; exit 1; }
		echo "| $path | $version | $(licence "$dir/$file") |"
	done <"$work/mods"
	section() { # TITLE FILE...
		title=$1
		shift
		echo
		echo "## $title"
		for f in "$@"; do
			echo
			echo '```text'
			sed 's/[[:space:]]*$//' "$f"
			echo '```'
		done
	}
	section "Go standard library" "$(go env GOROOT)/LICENSE"
	while read -r path version; do
		dir=$(go list -m -f '{{.Dir}}' "$path")
		files=$(ls "$dir" | grep -E '^(LICENSE|LICENSE\.txt|LICENSE\.md|COPYING|NOTICE|NOTICE\.txt)$' | sed "s|^|$dir/|")
		# shellcheck disable=SC2086 # one word per file, no spaces in module paths
		section "$path $version" $files
	done <"$work/mods"
	echo
	echo "## Data built in"
	echo
	echo "\`security password check\` holds a list of the 1000 most common passwords:"
	echo "\`Passwords/Common-Credentials/Pwdb_top-1000.txt\` of SecLists"
	echo "(github.com/danielmiessler/SecLists, commit"
	echo "12274c98fdebe98c7a7284914436a472ed469aed), in \`internal/pwx/common.txt\`."
	section "SecLists" internal/pwx/common-LICENSE.txt
} >"$out"
cp "$out" THIRD_PARTY_NOTICES.md
echo "wrote THIRD_PARTY_NOTICES.md ($(wc -l <"$work/mods" | tr -d ' ') modules)"
