#!/bin/sh
# Writes the Scoop manifest of one toolips release to stdout, from the
# release's checksums.txt. The release workflow runs it on every release
# it publishes and pushes the result to sgnd/scoop-bucket
# (bucket/toolips.json).
# Usage: scripts/scoop-manifest.sh vX.Y.Z dist/checksums.txt
set -eu

tag=$1
sums=$2
# the tag goes into URLs and JSON strings: nothing but vX.Y.Z
# (awk matches the whole value: grep would pass a second line after a good one)
TAG=$tag awk 'BEGIN { exit ENVIRON["TAG"] !~ /^v[0-9]+\.[0-9]+\.[0-9]+$/ }' || {
  echo "scoop-manifest: $tag is not vX.Y.Z" >&2
  exit 2
}

# sha prints the SHA-256 of one archive, as checksums.txt names it.
# (awk checks the whole value: grep would pass a second sum line after a
# good one; a length test, because not every awk knows {64})
sha() {
  s=$(awk -v f="$1" '$2 == f { print $1 }' "$sums")
  if S=$s awk 'BEGIN { s = ENVIRON["S"]; exit !(length(s) == 64 && s !~ /[^0-9a-f]/) }'; then
    echo "$s"
    return
  fi
  echo "scoop-manifest: $sums has no SHA-256 for $1" >&2
  exit 1
}

base="https://github.com/sgnd/toolips/releases/download/$tag"
amd64=$(sha toolips_windows_amd64.zip)
arm64=$(sha toolips_windows_arm64.zip)

cat <<EOF
{
    "##": "Written by the release workflow of sgnd/toolips (scripts/scoop-manifest.sh) from the signed checksums.txt of $tag. Do not edit by hand.",
    "version": "${tag#v}",
    "description": "Command-line tool for PDF, image, QR code and TLS work on your own computer",
    "homepage": "https://github.com/sgnd/toolips",
    "license": "AGPL-3.0-only",
    "architecture": {
        "64bit": {
            "url": "$base/toolips_windows_amd64.zip",
            "hash": "$amd64"
        },
        "arm64": {
            "url": "$base/toolips_windows_arm64.zip",
            "hash": "$arm64"
        }
    },
    "bin": "toolips.exe"
}
EOF
