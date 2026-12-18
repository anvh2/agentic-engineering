#!/usr/bin/env bash
# Run from the repository root. The supplied bundle is copied before signing.
#
# internal: ad hoc signature with the hardened runtime, launch smoke, DMG.
# signed:   Developer ID signature with the hardened runtime, launch smoke,
#           notarize and staple the app, then sign, notarize and staple the
#           DMG, then check the mounted DMG the way Gatekeeper will.
set -euo pipefail

die() { printf '::error::%s\n' "$*" >&2; exit 1; }

[[ $# -eq 3 ]] || die "Usage: $0 {internal|signed} APP_BUNDLE VERSION"
mode=$1
source_app=$2
version=$3
[[ "$mode" == internal || "$mode" == signed ]] || die "Unknown packaging mode: $mode"
[[ "$version" =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]*$ ]] || die "Invalid package version."
if [[ "$mode" == signed ]]; then
  missing=()
  for setting in MACOS_CERTIFICATE_BASE64 MACOS_CERTIFICATE_PASSWORD MACOS_SIGNING_IDENTITY APPLE_ID APPLE_TEAM_ID APPLE_APP_PASSWORD; do
    [[ -n "${!setting:-}" ]] || missing+=("$setting")
  done
  ((${#missing[@]} == 0)) || die "Signing is not configured, so no DMG was produced. Missing in the macos-signing environment: ${missing[*]}. See docs/operations/macos-release.md."
  [[ "$MACOS_SIGNING_IDENTITY" == "Developer ID Application: "* ]] || die "A Developer ID Application identity is required."
fi
[[ "$(uname -s)" == Darwin && "$(uname -m)" == arm64 ]] || die "Packaging requires an Apple Silicon Mac."

entitlements="$(pwd)/app/build/darwin/entitlements.plist"
[[ -f "$entitlements" ]] || die "Missing $entitlements"
plutil -lint "$entitlements" >/dev/null || die "Invalid entitlements file."

work="$(mktemp -d)"
keychain=""
mounted=""
cleanup() {
  if [[ -n "$mounted" ]]; then hdiutil detach "$mounted" -force >/dev/null 2>&1 || true; fi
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
plist_value NSAppleEventsUsageDescription >/dev/null || die "Info.plist lacks NSAppleEventsUsageDescription, which opening Terminal needs."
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
# The bundle holds one Mach-O and no nested code. Refuse anything else, so that
# a future helper or framework is not sealed unsigned by accident.
nested="$(find "$app/Contents" -type f -perm -u+x ! -path "$executable" -print -quit)"
[[ -z "$nested" ]] || die "Unexpected executable inside the bundle: ${nested#"$staging"/}. Sign nested code before the app."

notarize() {
  local file=$1 label=$2 result status id
  result="$work/notary-${label// /-}.json"
  # notarytool prints no credentials, and GitHub masks the secrets as well.
  xcrun notarytool submit "$file" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" \
    --wait --timeout 40m --output-format json > "$result" || true
  status="$(plutil -extract status raw -o - "$result" 2>/dev/null || echo unknown)"
  id="$(plutil -extract id raw -o - "$result" 2>/dev/null || true)"
  if [[ "$status" != Accepted ]]; then
    cat "$result" >&2 || true
    if [[ -n "$id" ]]; then
      xcrun notarytool log "$id" --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD" >&2 || true
    fi
    die "Notarization of the $label did not succeed: $status"
  fi
  echo "Notarized the $label (submission $id)."
}

# Launch the sealed bundle briefly with a scratch data directory. This is the
# only check here that runs the app under the hardened runtime before a user does.
smoke_launch() {
  local data log pid alive=false
  data="$(mktemp -d)"
  log="$work/launch.log"
  AE_DATA_DIR="$data" "$executable" > "$log" 2>&1 &
  pid=$!
  for _ in $(seq 1 20); do
    sleep 1
    kill -0 "$pid" 2>/dev/null || break
  done
  if kill -0 "$pid" 2>/dev/null; then
    alive=true
    kill -TERM "$pid" 2>/dev/null || true
    for _ in $(seq 1 10); do sleep 1; kill -0 "$pid" 2>/dev/null || break; done
    kill -KILL "$pid" 2>/dev/null || true
  fi
  wait "$pid" 2>/dev/null || true
  # The app starts its orphan-process watcher from the same executable in a
  # session of its own, and it stays up to 10 seconds after the app is gone.
  # While it runs it holds the staged bundle, and hdiutil create fails with
  # "Resource busy", so wait for every process of this executable to end.
  for _ in $(seq 1 30); do
    pgrep -f -- "$executable" >/dev/null 2>&1 || break
    sleep 1
  done
  if pgrep -f -- "$executable" >/dev/null 2>&1; then
    echo "warning: a process of the staged Antra.app was still running 30 seconds after the launch smoke; stopping it." >&2
    pkill -KILL -f -- "$executable" 2>/dev/null || true
    sleep 1
  fi
  rm -rf "$data"
  if [[ "$alive" != true ]]; then
    sed -e 's/^/  launch: /' "$log" >&2 || true
    die "Antra.app exited within 20 seconds of launch under the hardened runtime."
  fi
  echo "Launch smoke passed: Antra.app stayed up for 20 seconds with a scratch data directory."
}

if [[ "$mode" == signed ]]; then
  keychain="$work/signing.keychain-db"
  keychain_password="$(openssl rand -hex 32)"
  certificate="$work/developer-id.p12"
  (umask 077; printf '%s' "$MACOS_CERTIFICATE_BASE64" | base64 -D > "$certificate")
  security create-keychain -p "$keychain_password" "$keychain"
  security set-keychain-settings -lut 3600 "$keychain"
  security unlock-keychain -p "$keychain_password" "$keychain"
  security import "$certificate" -k "$keychain" -f pkcs12 -P "$MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
  rm -f "$certificate"
  security set-key-partition-list -S apple-tool:,apple: -s -k "$keychain_password" "$keychain" >/dev/null
  codesign --force --sign "$MACOS_SIGNING_IDENTITY" --keychain "$keychain" --options runtime --timestamp \
    --entitlements "$entitlements" "$app"
  signature="$(codesign --display --verbose=4 "$app" 2>&1)"
  grep -Fxq "TeamIdentifier=$APPLE_TEAM_ID" <<< "$signature" || die "Signed bundle has an unexpected Apple Team ID."
  grep -Eq '^CodeDirectory .*flags=.*runtime' <<< "$signature" || die "Signed bundle lacks the hardened runtime."
else
  # Seal the bundle with the same runtime and entitlements as a release, so
  # that the launch smoke runs what users will run.
  codesign --force --sign - --options runtime --entitlements "$entitlements" "$app"
fi
codesign --verify --deep --strict --verbose=2 "$app"
smoke_launch

if [[ "$mode" == signed ]]; then
  # Notarize and staple the app itself, so that it still opens after being
  # dragged out of the DMG on a Mac that cannot reach Apple at first launch.
  ditto -c -k --keepParent "$app" "$work/Antra-notarize.zip"
  notarize "$work/Antra-notarize.zip" app
  xcrun stapler staple "$app"
  xcrun stapler validate "$app"
  codesign --verify --deep --strict --verbose=2 "$app"
fi

ln -s /Applications "$staging/Applications"
name="Antra-$version-darwin-arm64.dmg"
image="$work/$name"
# hdiutil's own size estimate for -srcfolder ran short for the hardened,
# entitlement-signed bundle ("No space left on device" while copying the
# executable), so size the volume from the staged content with headroom.
staged_mb="$(du -sm "$staging" | cut -f1)"
hdiutil create -volname Antra -srcfolder "$staging" -format UDZO -size "$((staged_mb * 2 + 64))m" "$image"
if [[ "$mode" == signed ]]; then
  codesign --sign "$MACOS_SIGNING_IDENTITY" --keychain "$keychain" --timestamp --identifier io.github.anvh2.antra.dmg "$image"
  notarize "$image" "disk image"
  xcrun stapler staple "$image"
  xcrun stapler validate "$image"
  codesign --verify --verbose=2 "$image"
  spctl --assess --type open --context context:primary-signature --verbose=4 "$image"
fi
hdiutil verify "$image"

if [[ "$mode" == signed ]]; then
  # Check what a user gets: the app as it sits inside the final DMG.
  mounted="$work/mount"
  mkdir -p "$mounted"
  hdiutil attach "$image" -readonly -nobrowse -noautoopen -mountpoint "$mounted" >/dev/null
  shipped="$mounted/Antra.app"
  [[ -L "$mounted/Applications" ]] || die "The DMG lacks the Applications shortcut."
  codesign --verify --deep --strict --verbose=2 "$shipped"
  xcrun stapler validate "$shipped"
  spctl --assess --type execute --verbose=4 "$shipped" 2>&1 | tee "$work/spctl.txt"
  grep -q 'source=Notarized Developer ID' "$work/spctl.txt" || die "Gatekeeper does not see the shipped app as notarized Developer ID."
  if command -v syspolicy_check >/dev/null; then
    syspolicy_check distribution "$shipped"
  fi
  hdiutil detach "$mounted" >/dev/null
  mounted=""
fi

mkdir -p dist
mv "$image" "dist/$name"
(cd dist && shasum -a 256 "$name" > SHA256SUMS.txt)
