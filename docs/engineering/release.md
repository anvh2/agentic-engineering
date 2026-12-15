# Release: macOS alpha

Status: **Current**, checked against `.github/workflows/release.yml`, `app/wails.json` and `app/build/darwin/Info.plist` at `51554ae5` (2026-12-15). Nothing on this page has been run by the documentation pass; the packaging steps need macOS.

## What is shipped

| Item | Value | Source |
|---|---|---|
| Bundle | `Antra.app`, executable `Contents/MacOS/Antra` | `app/wails.json` (`name`, `outputfilename`, `productName`) |
| Version | `0.1.0` (`CFBundleShortVersionString`) | `app/wails.json` `info.productVersion` |
| Bundle identifier | `com.wails.Agentic Engineering` (unchanged, generic) | `app/build/darwin/Info.plist` |
| Minimum macOS | 10.13 declared; built and checked on Apple Silicon only | `Info.plist`; `release.yml` asserts `arm64` |
| Data directory | Unchanged: `~/Library/Application Support/agentic-engineering/v2` unless `AE_DATA_DIR` is set | `app/config/config.go` |
| Signing | Not Developer ID signed and not notarized | `release.yml` release notes |

Renaming the bundle to Antra did not change the bundle identifier or the data directory. **An existing installation does not keep its data.** A data directory created by a build before migration 057 is upgraded on first launch, and every project, agent, role, setting, knowledge source, issue, execution and usage row is discarded. A verified backup `collaboration.sqlite.v<N>-*.bak` and a `*.report.json` are left beside the database, and the app does not say so (engineering audit finding A-01, 2026-12-15). A fresh install is not affected. Putting the backup back in place does not help with this build, because the next launch upgrades it again; the old rows can be read only with an earlier build or with SQLite tools. Details: [database](../architecture/database.md#migrations-and-upgrades). This paragraph must be revised once the Owner decides how the alpha handles A-01.

## How the workflow packages it

`release.yml`, job `package` on `macos-15` (90-minute timeout):

1. Set up Go and Node and build the frontend (`.github/actions/setup-go-app`).
2. `npm run typecheck` and `npm test` in `app/frontend`.
3. Assert an `arm64` runner, `go vet ./...`, install Wails v2.10.2, then `wails build -clean -skipbindings -platform darwin/arm64 -ldflags "$(tools/ldflags.sh)"`. The ldflags stamp the commit, because Wails builds with `-buildvcs=false`; the app then logs its exact `revision` at startup.
4. Check the bundle (`Antra.app` exists, the executable is `arm64`, `CFBundleName` is `Antra`), stage it with an `/Applications` link and make `Antra-<version>-darwin-arm64.dmg` with `hdiutil`, verify it, and write `SHA256SUMS.txt`. `<version>` is the tag name, or `dev-<12-char sha>` for a non-tag run.
5. Upload the DMG and checksum as the `antra-macos-arm64` artifact.

Job `release` (tags only, Linux, `contents: write`) downloads the artifact and runs `gh release create <tag> … --verify-tag --draft --prerelease` with fixed notes that say signing and notarization are not configured.

The job also runs on pull requests that touch `release.yml`, `app/wails.json` or `app/build/**`, and can be run manually to get a development DMG from the Actions artifacts.

The release workflow checks the frontend and `go vet` and builds; it does **not** run the Go test suites. Full CI and native acceptance remain separate gates.

## How to cut an alpha

After CI has passed on the head of the merged pull request (CI does not run on pushes to `master`; see [CI/CD](ci-cd.md)) and a native acceptance run has been recorded for the SHA you are about to tag ([testing](testing.md)):

```sh
git switch master
git pull --ff-only origin master
git tag v0.1.0-alpha.1
git push origin v0.1.0-alpha.1
```

Then, before publishing the draft by hand, on a clean Mac:

- [ ] Verify the DMG against `SHA256SUMS.txt`.
- [ ] Install, start, and check the startup log's `revision`.
- [ ] Check native adapter detection under **Team > Harnesses**.
- [ ] Check that data persists across a restart.
- [ ] Install over a data directory from an earlier build (before migration 057) and confirm that what happens matches the Owner's decision on audit finding A-01, and that the release notes say it.
- [ ] Launch from Finder (not from Terminal), so the app gets the GUI `PATH`, and run one delivery through to a draft pull request. This checks that `gh` is found (audit finding A-02).
- [ ] Check that the [install and first-run steps](../product/overview.md#installing-and-first-run-alpha) still match the build.
- [ ] Review the release notes.

Downloads follow the repository's access controls. No separate public distribution repository is configured. Do not treat the DMG as a public-ready installer.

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

From the PR #207 packaging check ([report](../history/pr207/qa/09-packaging-verification.md), 2026-12-14, built before the Antra rename): strict `codesign --verify --deep --strict` failed on the ad-hoc signature (D-7), the bundle identifier is generic (D-8), and an Apple Events quit did not exit the app (D-10). Fixing signing, notarization and the identifier needs a decision and an Apple Developer account.

Third-party components downloaded at runtime: [ACP adapter licences](acp-adapter-licenses.md).
