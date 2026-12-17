#!/usr/bin/env bash
# Run from the repository root. The supplied bundle is copied before signing.
set -euo pipefail

die() { printf '%s\n' "$*" >&2; exit 1; }

[[ $# -eq 3 ]] || die "Usage: $0 {internal|signed} APP_BUNDLE VERSION"
mode=$1
source_app=$2
version=$3
[[ "$mode" == internal || "$mode" == signed ]] || die "Unknown packaging mode: $mode"
[[ "$version" =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]] || die "Invalid package version."
if [[ "$mode" == signed ]]; then
  for setting in MACOS_CERTIFICATE_BASE64 MACOS_CERTIFICATE_PASSWORD MACOS_SIGNING_IDENTITY APPLE_ID APPLE_TEAM_ID APPLE_APP_PASSWORD; do
    [[ -n "${!setting:-}" ]] || die "Missing macos-signing setting: $setting"
  done
  [[ "$MACOS_SIGNING_IDENTITY" == "Developer ID Application: "* ]] || die "A Developer ID Application identity is required."
fi
[[ "$(uname -s)" == Darwin && "$(uname -m)" == arm64 ]] || die "Packaging requires an Apple Silicon Mac."

work="$(mktemp -d)"
keychain=""
cleanup() {
  if [[ -n "$keychain" ]]; then security delete-keychain "$keychain" >/dev/null 2>&1 || true; fi
  rm -rf "$work"
}
trap cleanup EXIT
staging="$work/staging"
mkdir -p "$staging"
app="$staging/Antra.app"
ditto "$source_app" "$app"

plist="$app/Contents/Info.plist"
executable="$app/Contents/MacOS/Antra"
plist_value() { /usr/libexec/PlistBuddy -c "Print :$1" "$plist"; }
[[ "$(plist_value CFBundleName)" == Antra ]] || die "Unexpected app bundle name."
[[ "$(plist_value CFBundleExecutable)" == Antra && -x "$executable" ]] || die "Antra executable is missing or invalid."
[[ "$(lipo -archs "$executable")" == arm64 ]] || die "Antra executable must be arm64."
# Replace the old generic Wails identifier (which contains a space) in the
# distributed bundle before sealing it. The runtime resolves its data directory separately.
/usr/libexec/PlistBuddy -c 'Set :CFBundleIdentifier io.github.anvh2.antra' "$plist"
# Tell builds apart in Finder and to macOS: the release label in Get Info,
# and the CI run number (a monotonic integer) as the bundle build number.
/usr/libexec/PlistBuddy -c "Set :CFBundleGetInfoString Antra $version" "$plist"
if [[ "${GITHUB_RUN_NUMBER:-}" =~ ^[0-9]+$ ]]; then
  /usr/libexec/PlistBuddy -c "Set :CFBundleVersion $GITHUB_RUN_NUMBER" "$plist"
fi
# Ship `antra`, the agent CLI, as a relative link to the app executable so agent
# sessions can prepend Contents/Resources/bin to PATH. The link is created
# before sealing, so the bundle signature covers it.
cli_link="$app/Contents/Resources/bin/antra"
mkdir -p "$(dirname "$cli_link")"
ln -sfn ../../MacOS/Antra "$cli_link"
[[ "$(readlink "$cli_link")" == ../../MacOS/Antra && -x "$cli_link" ]] || die "The antra CLI link is invalid."

if [[ "$mode" == signed ]]; then
  keychain="$work/signing.keychain-db"
  keychain_password="$(openssl rand -hex 32)"
  certificate="$work/developer-id.p12"
  (umask 077; printf '%s' "$MACOS_CERTIFICATE_BASE64" | base64 -D > "$certificate")
  security create-keychain -p "$keychain_password" "$keychain"
  security set-keychain-settings -lut 3600 "$keychain"
  security unlock-keychain -p "$keychain_password" "$keychain"
  security import "$certificate" -k "$keychain" -f pkcs12 -P "$MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple: -s -k "$keychain_password" "$keychain" >/dev/null
  codesign --force --sign "$MACOS_SIGNING_IDENTITY" --keychain "$keychain" --options runtime --timestamp "$app"
  signature="$(codesign --display --verbose=4 "$app" 2>&1)"
  grep -Fxq "TeamIdentifier=$APPLE_TEAM_ID" <<< "$signature" || die "Signed bundle has an unexpected Apple Team ID."
else
  # Seal the complete bundle instead of relying on the Mach-O linker's ad hoc signature.
  codesign --force --sign - "$app"
fi
codesign --verify --deep --strict --verbose=2 "$app"

ln -s /Applications "$staging/Applications"
name="Antra-$version-darwin-arm64.dmg"
image="$work/$name"
hdiutil create -volname Antra -srcfolder "$staging" -format UDZO "$image"
if [[ "$mode" == signed ]]; then
  codesign --sign "$MACOS_SIGNING_IDENTITY" --keychain "$keychain" --timestamp --identifier io.github.anvh2.antra.dmg "$image"
  status_file="$work/notary.json"
  xcrun notarytool submit "$image" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" \
    --wait --timeout 40m --output-format json > "$status_file"
  status="$(plutil -extract status raw -o - "$status_file")"
  [[ "$status" == Accepted ]] || die "Notarization did not succeed: $status"
  xcrun stapler staple "$image"
  xcrun stapler validate "$image"
  codesign --verify --verbose=2 "$image"
fi
hdiutil verify "$image"
mkdir -p dist
mv "$image" "dist/$name"
(cd dist && shasum -a 256 "$name" > SHA256SUMS.txt)
