#!/usr/bin/env bash
# Checks that the Litestream replica's LTX files form one unbroken chain of transaction ids on
# every compaction level (0-3). Read-only: it lists files and never changes the replica.
#
#   scripts/check-replica.sh gs://<project_id>-db/analytics
#   scripts/check-replica.sh ./replica-copy       # a local copy, e.g. from `gcloud storage cp -r`
#
# Two instances replicating at the same time (Cloud Run can briefly run more than
# max_instance_count) write the same transaction ids twice, so a level gets overlapping files.
# Litestream then logs "compaction failed ... non-contiguous transaction ids" on every
# compaction of the next level. See deploy/gcp/README.md, "Litestream compaction fails".
#
# Exit status: 0 when every level is contiguous, 1 when it found an overlap or a gap, found no
# files at all, or could not list the replica.
set -euo pipefail

src=${1:-${LITESTREAM_REPLICA_URL:-}}
if [ -z "$src" ]; then
  echo "usage: $0 gs://bucket/path | <local directory>" >&2
  exit 2
fi
src=${src%/}

if [[ $src != gs://* ]] && [ ! -d "$src/ltx" ]; then
  echo "error: $src/ltx does not exist; is $src a Litestream replica?" >&2
  exit 1
fi

# Prints the file names on one level. A level with no files is empty, not an error; any other
# gcloud failure (credentials, a wrong bucket) stops the check instead of passing it.
list() {
  local dir="$src/ltx/$1"
  if [[ $src != gs://* ]]; then
    if [ -d "$dir" ]; then
      ls "$dir"
    fi
    return 0
  fi

  local out
  if out=$(gcloud storage ls "$dir/" 2>&1); then
    while read -r path; do
      echo "${path##*/}"
    done <<<"$out"
    return 0
  fi
  if [[ $out == *"matched no objects"* ]]; then
    return 0
  fi
  echo "error: gcloud storage ls $dir/ failed:" >&2
  echo "$out" >&2
  return 1
}

problems=0
checked=0
drop=()
for level in 0 1 2 3; do
  files=$(list "$level")
  prev=""
  # Ids are fixed-width hex, so a plain sort orders files by (min, max).
  while read -r file; do
    [[ $file =~ ^([0-9a-f]{16})-([0-9a-f]{16})\.ltx$ ]] || continue
    checked=$((checked + 1))
    min=$((16#${BASH_REMATCH[1]}))
    max=$((16#${BASH_REMATCH[2]}))
    if [ -n "$prev" ] && [ "$min" -le "$prev" ]; then
      echo "L$level: overlap: $file starts at or before $(printf '%016x' "$prev"), the end of the chain so far"
      drop+=("ltx/$level/$file")
      problems=1
      continue
    fi
    if [ -n "$prev" ] && [ "$min" -gt $((prev + 1)) ]; then
      echo "L$level: gap: nothing between $(printf '%016x' "$prev") and $file"
      problems=1
    fi
    prev=$max
  done < <(sort <<<"$files")
done

if [ "$checked" -eq 0 ]; then
  echo "error: no LTX files on any level under $src/ltx, so there was nothing to check" >&2
  exit 1
fi

if [ "$problems" -eq 0 ]; then
  echo "ok: every level is contiguous ($checked files)"
  exit 0
fi

if [ "${#drop[@]}" -gt 0 ]; then
  echo
  echo "Dropping these files would leave one chain per level (check for a gap above first, and"
  echo "follow the runbook before deleting anything):"
  for f in "${drop[@]}"; do
    echo "  $src/$f"
  done
fi
exit 1
