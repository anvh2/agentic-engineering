# ACP adapter licensing and third-party notices

Status: **Current**, checked against `app/internal/external/acpadapter/manifest.go` at `51554ae5` (2026-12-15). **One open blocker** (Claude adapter binary). Issue #132.

The application never bundles or redistributes these components. On first use, or
when the user asks, the user's machine downloads each pinned artifact from its
upstream release, verifies its digest and installs it under
`<data dir>/adapters/`. Nothing is installed globally.

| Component | Version | Source | Licence | Status |
| --- | --- | --- | --- | --- |
| `codex-acp` | 2.13.0 | npm `@agentclientprotocol/codex-acp` (sha512 pinned) | Apache-2.0 (package `LICENSE`) | Approved. `LICENSE` is extracted next to the bundle. |
| Node.js runtime | 22.23.5 | nodejs.org release archives (sha256 pinned per platform) | MIT with bundled third-party notices | Approved. `LICENSE` is extracted next to the binary. |
| `claude-agent-acp` standalone binary | 0.115.0 | upstream GitHub release archives (sha256 pinned per platform) | Adapter source Apache-2.0; the compiled binary embeds the Claude Agent SDK, licensed "SEE LICENSE IN README.md" (Anthropic) | **Pending.** The archive ships no licence or notice file. |

## Open blocker: Claude adapter binary

- The application treats this component as `LicensePending`. It is not downloaded
  on lazy first use; the UI asks for explicit confirmation ("Review and install")
  and the manager refuses with `consent_required` without it.
- Resolution needed from the owner or legal: confirm that the user's machine may
  fetch the binary from the upstream release, and where its notice text lives.
  Once confirmed, set `License: LicenseApproved` in
  `app/internal/external/acpadapter/manifest.go` and add the notice to `Notices`.
- Alternative if it is refused: run the Claude adapter from its npm package on
  the managed Node runtime, as Codex does.

## Not verified

- The Linux archive layout of the Claude release (the entry name inside
  `claude-agent-acp-linux-*.tar.gz`) was not unpacked on a Linux host. The macOS
  archives were checked against their pinned digests.
- No native inference was run. The ACP handshake is checked against a fake
  adapter in tests; a real Claude or Codex turn needs the owner's approval.

## Consent is not a licence

The "Review and install" confirmation lets a user choose to download the upstream
artifact onto their own machine. It is not evidence of redistribution rights and
does not change `LicensePending`; the status stays pending after a consented
install (covered by `TestConsentDoesNotChangeTheLicenceStatus`). The application
does not bundle or mirror the binary.

## Checksum provenance

Digests are recorded in `manifest.go` from upstream metadata at pin time, and the
installer rejects any download that differs. They are not independently
signature-verified.

| Component | Where the pinned digest came from | Independently re-hashed |
| --- | --- | --- |
| Claude adapter archives | `digest` field of the upstream GitHub release assets (v0.115.0) | darwin-arm64 archive downloaded and hashed locally; the other three platforms are taken from the release metadata only |
| Node.js archives | nodejs.org `SHASUMS256.txt` for the pinned release | not re-hashed |
| Codex adapter | npm registry `integrity` (sha512) of 2.13.0 | package unpacked and inspected locally |

Updating a pin means updating version, URL, size and digest together and reviewing
the diff; the manifest test fails if a platform or digest is missing.

## Installation safeguards (verified with fixtures)

- Extraction rejects `..` paths, links (symlink/hardlink) and non-regular files,
  creates files with `O_EXCL`, and caps entry and archive size.
- Installation happens in a private staging directory and is published with an
  atomic rename; the previous version is restored if the rename fails.
- A cross-process `flock` keeps a second application instance from installing the
  same adapter; a test with two managers on one root downloads once.
- A component counts as installed only if its marker matches the pinned digest and
  version and its entry is a regular executable file of the recorded size (a
  symlink does not qualify).
- The ACP handshake cache is keyed by adapter version, runtime version, file
  identity (size and modification time of the entry), CLI path and CLI version.
  It is not a content hash: a same-size edit that preserves the modification time
  is not detected.
