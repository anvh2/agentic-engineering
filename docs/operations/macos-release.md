# macOS alpha distribution

The release workflow packages `Antra.app` for Apple Silicon. The distributed
bundle now uses `io.github.anvh2.antra` instead of the generic Wails identifier.
This does not change Antra's data directory.

## Internal test artifacts

Relevant pull requests and manual runs with **sign** unchecked produce
`antra-macos-arm64` in GitHub Actions. These bundles have a verified ad hoc
signature but are not Developer ID signed or notarized. A successful build or
artifact upload does not mean a downloaded app will pass Gatekeeper. Do not use
an internal artifact as the public installer or disable Gatekeeper to open it.

## Signed artifacts and draft releases

Set up a GitHub Actions environment named `macos-signing`. Restrict deployments
to `master` and alpha tags (`v*-alpha.*`), protect who may create those tags,
and require a deployment reviewer if available. Only place credentials in this
environment; do not expose them as pull request inputs, workflow output, or in Git.

| Setting | Where | Value |
| --- | --- | --- |
| `MACOS_CERTIFICATE_BASE64` | Environment secret | Base64-encoded Developer ID Application PKCS#12 export including its private key |
| `MACOS_CERTIFICATE_PASSWORD` | Environment secret | Password for the PKCS#12 export |
| `MACOS_SIGNING_IDENTITY` | Environment variable | Full `Developer ID Application: ...` identity |
| `APPLE_TEAM_ID` | Environment variable | Developer ID signing and notarization team identifier |
| `APPLE_ID` | Environment secret | Apple Account used for notarization |
| `APPLE_APP_PASSWORD` | Environment secret | App-specific password for that Apple Account |

See [GitHub's temporary keychain guidance](https://docs.github.com/en/actions/how-tos/deploy/deploy-to-third-party-platforms/sign-xcode-applications)
and [Apple's packaging guidance](https://developer.apple.com/documentation/xcode/packaging-mac-software-for-distribution).
Run the workflow manually on `master` with **sign** checked for a signed test
artifact without a release. After reviewing CI and native acceptance on
`master`, an authorized maintainer can push an alpha tag:

```sh
git switch master
git pull --ff-only origin master
git tag v0.1.0-alpha.1
git push origin v0.1.0-alpha.1
```

The signed job only handles commits on `master`. It signs the app with the
hardened runtime, then signs, notarizes, staples, and verifies the DMG before
generating `SHA256SUMS.txt`. Missing settings or a failed check stop the run
without making a release draft. A successful tag run creates a **draft**
prerelease with the notarized DMG and checksum. Publish only after review.

## Clean-Mac smoke before publication

1. On a clean Apple Silicon Mac, download the exact signed candidate through
   the browser and verify it with `shasum -a 256 -c SHA256SUMS.txt`.
2. Open the DMG and drag `Antra.app` to Applications. Open it from Finder
   with normal security settings. Stop if Gatekeeper reports damage or blocks
   it; capture the warning and recheck the downloaded DMG and app signature.
3. Use a disposable macOS profile and test repository with no real data. With
   the same packaged build, Codex version, and ordinary permissions, try the
   same harmless README edit separately in Director Chat and in a Working issue.
   Start from the same repository state for each attempt. Record which path
   fails, the visible stop reason, and whether an approval request was observed.
   Do not retry on a work repository or loosen permissions to get a pass.
4. Take the Working issue through review and owner Accept. Confirm a real
   draft PR contains the accepted README diff; do not merge it. Quit and
   relaunch Antra with the same test profile; verify the new issue and activity
   history are still present.
5. Record the source revision, artifact checksum, macOS version, and checks run.
   Linux validation cannot exercise Apple signing, notarization, Gatekeeper,
   the desktop UI, or native inference. Keep macOS smoke evidence separate
   from CI, build success, and notarization.

The release workflow checks frontend and Go vet/build; full CI and native
acceptance remain separate release gates.
