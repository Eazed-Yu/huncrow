#!/usr/bin/env bash
# Bump mygo.json, create the release commit and tag, and optionally push both.
set -euo pipefail

usage() {
  printf 'Usage: %s -v <x.y.z> [-p]\n' "$(basename "$0")" >&2
  exit 2
}

version="" push=false
while getopts ':v:p' opt; do
  case "$opt" in
    v) version="$OPTARG" ;;
    p) push=true ;;
    *) usage ;;
  esac
done
shift $((OPTIND - 1))

[[ $# -eq 0 && -n "$version" ]] || usage
if [[ ! "$version" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf 'Version must use x.y.z format, got: %s\n' "$version" >&2
  exit 2
fi

root="$(git rev-parse --show-toplevel)"
cd "$root"
config=mygo.json tag="v$version"

if ! git diff --quiet -- "$config" || ! git diff --cached --quiet -- "$config"; then
  printf 'Commit or discard changes to %s before bumping the version.\n' "$config" >&2
  exit 1
fi

if git show-ref --verify --quiet "refs/tags/$tag"; then
  printf 'Local tag already exists: %s\n' "$tag" >&2
  exit 1
fi

if [[ "$push" == true ]]; then
  branch="$(git branch --show-current)"
  if [[ -z "$branch" ]]; then
    printf 'Cannot push from a detached HEAD.\n' >&2
    exit 1
  fi
  git remote get-url origin >/dev/null
  if git ls-remote --exit-code --tags origin "refs/tags/$tag" >/dev/null; then
    printf 'Remote tag already exists: %s\n' "$tag" >&2
    exit 1
  else
    status=$?
    # ls-remote uses 2 for a successful query that matched no refs.
    [[ "$status" -eq 2 ]] || exit "$status"
  fi
fi

# Preserve every byte of the configuration except the top-level version value.
current="$(python3 - "$config" "$version" <<'PY'
import json
from pathlib import Path
import re
import sys

path, version = Path(sys.argv[1]), sys.argv[2]
text = path.read_bytes().decode("utf-8")
config = json.loads(text)
current = config["version"]
pattern = r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
if not isinstance(current, str) or not re.fullmatch(pattern, current):
    raise SystemExit(f"{path} has a version that is not x.y.z: {current}")
if current == version:
    raise SystemExit(f"{path} is already at {version}.")
if tuple(map(int, version.split("."))) <= tuple(map(int, current.split("."))):
    raise SystemExit(f"{version} is not above the current version {current}.")

expected = {**config, "version": version}
for match in re.finditer(r'"version"\s*:\s*("' + re.escape(current) + r'")', text):
    start, end = match.span(1)
    updated = text[:start] + json.dumps(version) + text[end:]
    if json.loads(updated) == expected:
        path.write_bytes(updated.encode("utf-8"))
        break
else:
    raise SystemExit(f"Could not set the version in {path}.")
print(current)
PY
)"

git commit --only -m "chore(release): bump version to $version" -- "$config"
git tag -a "$tag" -m "Release $tag"

if [[ "$push" == true ]]; then
  git push --atomic origin "refs/heads/$branch" "refs/tags/$tag"
fi

printf 'Bumped %s to %s, committed and tagged %s.\n' "$current" "$version" "$tag"
if [[ "$push" == false ]]; then
  printf 'Push with: git push --atomic origin HEAD refs/tags/%s\n' "$tag"
fi
