#!/usr/bin/env bash
# Credential-free checks for preparation and cleanup failures.
set -euo pipefail
script="$(cd "$(dirname "$0")" && pwd)/macos-release.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if env -i PATH="$PATH" bash "$script" prepare > "$work/output" 2>&1; then
  echo 'Missing secrets unexpectedly accepted' >&2
  exit 1
fi
grep -F 'Required secret MACOS_CERTIFICATE_P12_BASE64 is not set' "$work/output"

source "$script"
identity='Developer ID Application: Fixture'
valid="  1) 0123456789ABCDEF0123456789ABCDEF01234567 \"$identity\""
development='  2) 0123456789ABCDEF0123456789ABCDEF01234567 "Apple Development: Fixture"'
[[ "$(printf '%s\n' "$valid" "$development" '     2 valid identities found' | select_signing_identity)" == "$identity" ]]
for fixture in "$development" "$valid"$'\n'"$valid"; do
  if printf '%s\n' "$fixture" | select_signing_identity > "$work/output" 2>&1; then
    echo 'Ambiguous or missing Developer ID identity unexpectedly accepted' >&2
    exit 1
  fi
  grep -F 'Expected exactly one valid Developer ID Application identity' "$work/output"
done

if (cd "$work" && bash "$script" verify amd64) > "$work/output" 2>&1; then
  echo 'Missing DMG unexpectedly accepted' >&2
  exit 1
fi
grep -F 'Expected exactly one Huncrow DMG in build/darwin-amd64, found 0' "$work/output"

mkdir -p "$work/bin" "$work/huncrow-signing"
printf '#!/bin/sh\necho "fixture: keychain deletion failed" >&2\nexit 9\n' > "$work/bin/security"
chmod +x "$work/bin/security"
touch "$work/huncrow-signing/"{signing.keychain-db,certificate.p12,AuthKey.p8}
status=0
PATH="$work/bin:$PATH" RUNNER_TEMP="$work" bash "$script" cleanup > "$work/output" 2>&1 || status=$?
[[ "$status" -eq 9 && ! -d "$work/huncrow-signing" ]]
grep -F 'fixture: keychain deletion failed' "$work/output"
echo 'macOS release failure-path checks passed'
