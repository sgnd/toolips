#!/bin/sh
# pre-tag-check.sh: refuses a release tag whose release steps are not done.
# Usage: sh scripts/pre-tag-check.sh vX.Y.Z
# Run before the tag is pushed (the kit's release.sh runs it from the commit to be tagged). It checks the three lines
# that CONTRIBUTING.md, "Make a release", asks for in the release pull request, the same ones the release workflow's
# signing step reads: install.sh NEWEST, the CHANGELOG section, and the plan's "Works today" line.
set -eu
version=${1:-}
case "$version" in
  v[0-9]*.[0-9]*.[0-9]*) ;;
  *) echo "pre-tag-check: give the version to tag, such as v1.2.0" >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
fail=0
newest=$(sed -n 's/^NEWEST="\(v[0-9.]*\)"$/\1/p' "$root/install.sh")
if [ "$newest" != "$version" ]; then
  echo "pre-tag-check: install.sh NEWEST is ${newest:-missing}, not $version" >&2
  fail=1
fi
if ! grep -q "^## $version - [0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]\$" "$root/CHANGELOG.md"; then
  echo "pre-tag-check: CHANGELOG.md has no section \"## $version - YYYY-MM-DD\"" >&2
  fail=1
fi
if ! grep -q "^As of $version\. " "$root/docs/plan.md"; then
  echo "pre-tag-check: docs/plan.md \"Works today\" does not start with \"As of $version.\"" >&2
  fail=1
fi
[ "$fail" -eq 0 ] && echo "pre-tag-check: $version is ready to tag"
exit "$fail"
