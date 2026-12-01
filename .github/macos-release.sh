#!/usr/bin/env bash
# Prepare signing credentials and verify MyGo output on GitHub macOS runners.
set -euo pipefail

select_signing_identity() {
  sed -nE 's/^[[:space:]]*[0-9]+\) [[:xdigit:]]{40} "(Developer ID Application: [^"]+)"[[:space:]]*$/\1/p' |
    jq -Rrse 'split("\n") | map(select(length > 0)) |
      if length == 1 then .[0]
      else error("Expected exactly one valid Developer ID Application identity, found \(length)") end'
}

if [[ "${BASH_SOURCE[0]}" != "$0" ]]; then return; fi

case "${1:-}" in
  prepare)
    for name in MACOS_CERTIFICATE_P12_BASE64 MACOS_CERTIFICATE_PASSWORD APPLE_API_KEY_P8 APPLE_API_KEY_ID APPLE_API_ISSUER_ID; do
      if [[ -z "${!name:-}" ]]; then
        echo "::error::Required secret $name is not set" >&2
        exit 1
      fi
    done

    credential_dir="${RUNNER_TEMP:?Expected runner temporary directory}/huncrow-signing"
    umask 077
    mkdir "$credential_dir"
    keychain="$credential_dir/signing.keychain-db"
    password="$(openssl rand -base64 32)"
    echo "::add-mask::$password"
    printf '%s' "$MACOS_CERTIFICATE_P12_BASE64" | base64 --decode > "$credential_dir/certificate.p12"
    printf '%s' "$APPLE_API_KEY_P8" | base64 --decode > "$credential_dir/AuthKey.p8"

    security list-keychains -d user > "$credential_dir/keychains.txt"
    security create-keychain -p "$password" "$keychain"
    security set-keychain-settings -lut 21600 "$keychain"
    security unlock-keychain -p "$password" "$keychain"
    security import "$credential_dir/certificate.p12" -k "$keychain" -P "$MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
    rm "$credential_dir/certificate.p12"
    security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" > /dev/null

    # Keep the runner's existing keychains available to codesign.
    search_list=("$keychain")
    while IFS= read -r line; do
      line="${line#*\"}"
      search_list+=("${line%\"*}")
    done < "$credential_dir/keychains.txt"
    security list-keychains -d user -s "${search_list[@]}"

    identity="$(security find-identity -v -p codesigning "$keychain" | select_signing_identity)"
    xcrun notarytool store-credentials huncrow-release --key "$credential_dir/AuthKey.p8" \
      --key-id "$APPLE_API_KEY_ID" --issuer "$APPLE_API_ISSUER_ID" --keychain "$keychain"
    rm "$credential_dir/AuthKey.p8"
    jq --arg identity "$identity" --arg keychain "$keychain" \
      '.macos.signingIdentity = $identity | .macos.notarize = {keychainProfile: "huncrow-release", keychain: $keychain}' \
      mygo.json > "$credential_dir/mygo.json"
    mv "$credential_dir/mygo.json" mygo.json
    ;;
  verify)
    arch="${2:-}"
    case "$arch" in
      amd64) mach_arch=x86_64 ;;
      arm64) mach_arch=arm64 ;;
      *) echo '::error::Expected amd64 or arm64 for macOS verification' >&2; exit 2 ;;
    esac
    dir="build/darwin-$arch"
    app="$dir/Huncrow.app"
    shopt -s nullglob
    images=("$dir"/huncrow-*-"$arch".dmg)
    if [[ "${#images[@]}" -ne 1 ]]; then
      echo "::error::Expected exactly one Huncrow DMG in $dir, found ${#images[@]}" >&2
      exit 1
    fi
    identity="$(jq -er '.macos.signingIdentity | select(type == "string" and startswith("Developer ID Application: "))' mygo.json)"
    actual_arch="$(xcrun lipo -archs "$app/Contents/MacOS/Huncrow")"
    if [[ "$actual_arch" != "$mach_arch" ]]; then
      echo "::error::Expected $mach_arch in $app, found $actual_arch" >&2
      exit 1
    fi
    codesign --verify --deep --strict --verbose=2 "$app"
    details="$(codesign --display --verbose=4 "$app" 2>&1)"
    if ! grep -Fqx "Authority=$identity" <<< "$details" || ! grep -Eq 'flags=.*\(.*runtime.*\)' <<< "$details"; then
      echo "::error::Expected the imported Developer ID and hardened runtime on $app" >&2
      exit 1
    fi
    xcrun stapler validate "$app"
    spctl --assess --type execute --verbose=2 "$app"
    codesign --verify --strict --verbose=2 "${images[0]}"
    xcrun stapler validate "${images[0]}"
    spctl --assess --type open --context context:primary-signature --verbose=2 "${images[0]}"
    ;;
  cleanup)
    credential_dir="${RUNNER_TEMP:?Expected runner temporary directory}/huncrow-signing"
    status=0
    if [[ -f "$credential_dir/signing.keychain-db" ]]; then
      security delete-keychain "$credential_dir/signing.keychain-db" || status=$?
    fi
    rm -rf "$credential_dir"
    exit "$status"
    ;;
  *) echo "Usage: $0 prepare|verify <amd64|arm64>|cleanup" >&2; exit 2 ;;
esac
