#!/usr/bin/env bash
# Prints the CHANGELOG.md section for a tag as the text of its GitHub release.
#
#   scripts/release-notes.sh v1.0.0
#
# A release candidate (v1.0.0-rc.1) uses the section of the version it leads up to.
set -euo pipefail

cd "$(dirname "$0")/.."

tag=${1:?usage: scripts/release-notes.sh TAG}
version=${tag#v}
version=${version%%-*}
repository=https://github.com/martinzachariassen/analytics-mlz-no

heading=$(grep -F "## [$version]" CHANGELOG.md || true)
if [ -z "$heading" ]; then
  echo "CHANGELOG.md has no section for $version" >&2
  exit 1
fi
if [[ "$tag" != *-* && ! "$heading" =~ \ -\ [0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
  echo "CHANGELOG.md has no release date for $version: $heading" >&2
  exit 1
fi

# GitHub shows every line break in a release, so wrapped lines are joined. It has no folder to
# resolve relative links from, so they point at the tag.
awk -v heading="$heading" '
  $0 == heading { inside = 1; next }
  inside && (/^## / || /^\[[^]]+\]: /) { exit }
  !inside { next }
  /^$/ || /^#/ || /^- / {
    if (text != "") print text
    text = $0
    if (text == "") print ""
    next
  }
  { sub(/^ +/, ""); text = (text == "" ? $0 : text " " $0) }
  END { if (text != "") print text }
' CHANGELOG.md | sed -E "/./,\$!d; s#\]\((docs|deploy|\.github)/#](${repository}/blob/${tag}/\1/#g"
