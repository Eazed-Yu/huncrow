#!/usr/bin/env bash
# Print the first-parent commit whose full CI push run on main a tag can reuse.
set -euo pipefail

if [[ $# -ne 2 ]]; then
  printf 'Usage: %s <owner/repo> <commit>\n' "$(basename "$0")" >&2
  exit 2
fi

repo="$1" head="$2"
deadline=$((SECONDS + 2400))

untouched() {
  local file base_config head_config
  # Keep the ignored paths in sync with ci.yml. Disabling rename detection
  # counts a source file moved into an ignored path as a removal.
  git diff --no-renames --name-only -z "$1" "$head" |
    while IFS= read -r -d '' file; do
      case "$file" in
        *.md | .docs/* | LICENSE | mygo.json) ;;
        *) exit 1 ;;
      esac
    done || return 1
  base_config="$(git show "$1:mygo.json" | jq -ecS 'objects | del(.version)')" || return 2
  head_config="$(git show "$head:mygo.json" | jq -ecS 'objects | del(.version)')" || return 2
  [[ "$base_config" == "$head_config" ]]
}

passed() {
  local run id status conclusion all_passed
  while :; do
    run="$(gh api "repos/$repo/actions/workflows/ci.yml/runs?head_sha=$1&branch=main&event=push&per_page=1" \
      --jq '.workflow_runs[0] // empty | "\(.id) \(.status) \(.conclusion)"')" || return 2
    [[ -n "$run" ]] || return 1
    read -r id status conclusion <<<"$run"
    [[ "$status" != completed ]] || break
    if [[ "$SECONDS" -ge "$deadline" ]]; then
      printf 'Gave up waiting for CI run %s on %s\n' "$id" "$1" >&2
      return 1
    fi
    printf 'Waiting for CI run %s on %s (%s)\n' "$id" "$1" "$status" >&2
    sleep 30
  done
  [[ "$conclusion" == success ]] || return 1
  # A version-only bump's successful run consists of planning and skipped jobs.
  all_passed="$(gh api "repos/$repo/actions/runs/$id/jobs?per_page=100" \
    --jq '.jobs | length > 1 and all(.conclusion == "success")')" || return 2
  [[ "$all_passed" == true ]]
}

ancestors="$(git rev-list --first-parent --max-count=20 "$head")"
while IFS= read -r sha; do
  if untouched "$sha"; then
    if passed "$sha"; then
      printf '%s\n' "$sha"
      exit 0
    else
      status=$?
      [[ "$status" -eq 1 ]] || exit "$status"
    fi
  else
    status=$?
    [[ "$status" -eq 1 ]] || exit "$status"
    printf '%s changes files the checks use since %s\n' "$head" "$sha" >&2
    exit 0
  fi
done <<<"$ancestors"
printf 'No passed CI run on main to reuse for %s\n' "$head" >&2
