# macOS alpha distribution

The release workflow packages the Antra.app desktop bundle for Apple Silicon. It does not change the bundle identifier or data directory.

The packaging job also runs on relevant pull requests. Run the workflow manually to obtain a development DMG from Actions artifacts. After reviewing CI and native acceptance on master, create an alpha tag:

```sh
git switch master
git pull --ff-only origin master
git tag v0.1.0-alpha.1
git push origin v0.1.0-alpha.1
```

The workflow creates a draft prerelease in this repository with a DMG and SHA256SUMS.txt. Verify the checksum, installation, startup, native adapter detection and persistence on a clean Mac before publishing manually. The package is not Developer ID signed or notarized; do not treat it as a public-ready installer. Repository access controls apply to downloads. No separate public distribution repository is configured.

The release workflow checks frontend and Go vet/build; full CI and native acceptance remain separate release gates.
