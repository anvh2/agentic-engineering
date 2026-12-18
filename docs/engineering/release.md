# Release: macOS alpha

Status: **Current**, checked against `.github/workflows/release.yml`, `app/tools/package-macos.sh`, `app/wails.json` and `app/build/darwin/Info.plist` on `master` (2026-12-18). Nothing on this page has been run by the documentation pass; the packaging steps need macOS. This page replaces `docs/operations/macos-release.md`.

## What is shipped

| Item | Value | Source |
|---|---|---|
| Bundle | `Antra.app`, executable `Contents/MacOS/Antra` | `app/wails.json` (`name`, `outputfilename`, `productName`) |
| Version | `0.1.0` (`CFBundleShortVersionString`) | `app/wails.json` `info.productVersion` |
| Bundle identifier | `io.github.anvh2.antra`, set at packaging time (the source `Info.plist` still says `com.wails.Agentic Engineering`) | `app/tools/package-macos.sh` |
| Minimum macOS | 10.13 declared; built and checked on Apple Silicon only | `Info.plist`; `release.yml` asserts `arm64` |
| Data directory | Unchanged: `~/Library/Application Support/agentic-engineering/v2` unless `AE_DATA_DIR` is set | `app/config/config.go` |
| Signing | Internal artifacts: verified ad hoc signature only. Tag and signed manual runs: Developer ID signed with the hardened runtime, notarized and stapled | `release.yml`, `package-macos.sh` |

Changing the bundle name and identifier did not change the data directory. **An existing installation does not keep its data.** A data directory created by a build before migration 057 is upgraded on first launch, and every project, agent, role, setting, knowledge source, issue, execution and usage row is discarded. A verified backup `collaboration.sqlite.v<N>-*.bak` and a `*.report.json` are left beside the database, and the app does not say so (engineering audit finding A-01, 2026-12-15). A fresh install is not affected. Putting the backup back in place does not help with this build, because the next launch upgrades it again; the old rows can be read only with an earlier build or with SQLite tools. Details: [database](../architecture/database.md#migrations-and-upgrades). This paragraph must be revised once the Owner decides how the alpha handles A-01.

## How the workflow packages it

`release.yml` has three jobs.

`package` (`macos-15`, 90-minute timeout) chooses a mode first: a tag push, or a manual run with **sign** checked, signs; anything else builds an internal artifact. A signed manual run on any branch other than `master` fails. It then sets up Go and Node (`.github/actions/setup-go-app`), runs `npm run typecheck` and `npm test`, asserts an `arm64` runner, runs `go vet ./...`, installs Wails v2.10.2 and runs `wails build -clean -skipbindings -platform darwin/arm64 -ldflags "$(tools/ldflags.sh)"`. The ldflags stamp the commit, because Wails builds with `-buildvcs=false`; the app logs its exact `revision` at startup.

- Internal mode runs `app/tools/package-macos.sh internal`, which sets the bundle identifier, applies and verifies an ad hoc signature, builds `Antra-dev-<12-char sha>-darwin-arm64.dmg` with an `/Applications` link, verifies it and writes `SHA256SUMS.txt`. The result is uploaded as `antra-macos-arm64`. It is not Developer ID signed or notarized: a successful build or upload does not mean a downloaded app passes Gatekeeper. Do not use it as the public installer or disable Gatekeeper to open it.
- Signed mode uploads the unsigned bundle for the next job.

`signed-package` runs in the `macos-signing` environment and calls `package-macos.sh signed`. It refuses to run without every setting below and a `Developer ID Application:` identity, signs the app with the hardened runtime in a temporary keychain, then signs, notarizes, staples and verifies the DMG before writing `SHA256SUMS.txt`. A missing setting or failed check stops the run with no release draft.

`release` (tags only, Linux, `contents: write`) downloads the notarized artifact and runs `gh release create <tag> … --verify-tag --draft --prerelease`.

The workflow also runs on pull requests that touch `release.yml`, `app/wails.json` or `app/build/**`, always in internal mode. It checks the frontend, `go vet` and the build; it does **not** run the Go test suites. Full CI and native acceptance remain separate gates.

### The `macos-signing` environment

Restrict its deployments to `master` and alpha tags (`v*-alpha.*`), protect who may create those tags, and require a deployment reviewer if available. Keep the credentials only in this environment, never in pull request inputs, workflow output or Git.

| Setting | Kind | Value |
|---|---|---|
| `MACOS_CERTIFICATE_BASE64` | Secret | Base64 Developer ID Application PKCS#12 export, including its private key |
| `MACOS_CERTIFICATE_PASSWORD` | Secret | Password for that export |
| `MACOS_SIGNING_IDENTITY` | Variable | Full `Developer ID Application: …` identity |
| `APPLE_TEAM_ID` | Variable | Signing and notarization team |
| `APPLE_ID` | Secret | Apple Account used for notarization |
| `APPLE_APP_PASSWORD` | Secret | App-specific password for that account |

See [GitHub's temporary keychain guidance](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications) and [Apple's packaging guidance](https://developer.apple.com/documentation/xcode/packaging-mac-software-for-distribution). Run the workflow by hand on `master` with **sign** checked to get a signed test artifact without a release.

## How to cut an alpha

After CI has passed on the head of the merged pull request (CI does not run on pushes to `master`; see [CI/CD](ci-cd.md)) and a native acceptance run has been recorded for the SHA you are about to tag ([testing](testing.md)), an authorized maintainer pushes the tag:

```sh
git switch master
git pull --ff-only origin master
git tag v0.1.0-alpha.1
git push origin v0.1.0-alpha.1
```

Then, before publishing the draft by hand, on a clean Apple Silicon Mac with a disposable macOS profile and a test repository holding no real data:

- [ ] Download the exact signed candidate through the browser and check it with `shasum -a 256 -c SHA256SUMS.txt`.
- [ ] Open the DMG, drag `Antra.app` to Applications and open it from Finder with normal security settings. Stop if Gatekeeper reports damage or blocks it; capture the warning and recheck the DMG and app signature.
- [ ] Check the startup log's `revision` and native adapter detection under **Team > Harnesses**.
- [ ] With the same build, Codex version and ordinary permissions, try the same harmless README edit separately in Director Chat and in a Working issue, from the same repository state. Record which path fails, the visible stop reason and whether an approval request appeared. Do not retry on a work repository or loosen permissions to get a pass.
- [ ] Take the Working issue through review and owner Accept, and confirm a real draft pull request holds the accepted README diff; do not merge it. Launching from Finder also checks that `gh` is found on the GUI `PATH` (audit finding A-02).
- [ ] Quit and relaunch with the same profile; the issue and its activity are still there.
- [ ] Install over a data directory from an earlier build (before migration 057) and confirm that what happens matches the Owner's decision on audit finding A-01, and that the release notes say it.
- [ ] Check that the [install and first-run steps](../product/overview.md#installing-and-first-run-alpha) still match the build, and review the release notes.
- [ ] Record the source revision, artifact checksum, macOS version and checks run. Linux validation cannot exercise signing, notarization, Gatekeeper, the desktop UI or native inference, so keep this evidence separate from CI, build success and notarization.

Downloads follow the repository's access controls. No separate public distribution repository is configured.

## Building locally

From `app/`, with Go, Node 22 and Wails v2.10.2:

```sh
(cd frontend && npm ci && npm run build)
wails build -ldflags "$(tools/ldflags.sh)"            # bundle in app/build/bin
wails dev -ldflags "$(tools/ldflags.sh)"              # development window
```

To check native packaging without touching your checkout, run `wails build -s -m -nosyncgomod` in an isolated copy that already has compiled frontend assets.

`wails dev` in browser mode logs `Unknown message from front end: runtime:ready`; it is harmless. Wails regenerates the TypeScript bindings in `app/frontend/src/wailsjs` (`wails generate module`).

## Known distribution gaps

The PR #207 packaging check ([report](../history/pr207/qa/09-packaging-verification.md), 2026-12-14, built before the Antra rename) found a strict `codesign --verify --deep --strict` failure on the ad hoc signature (D-7), a generic bundle identifier (D-8) and an Apple Events quit that did not exit the app (D-10). D-7 and D-8 are addressed by `package-macos.sh` (verified signatures, `io.github.anvh2.antra`). D-10 is unchanged. No signed, notarized DMG has been recorded yet.

Third-party components downloaded at runtime: [ACP adapter licences](acp-adapter-licenses.md).
