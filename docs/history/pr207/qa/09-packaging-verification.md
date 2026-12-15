# 9. Packaging verification

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Revision: `035bff08199a2ca92a49149083bfc189f43a6c7a`, built from a clean tree (the tree contained no change at build time).

## Build

```
cd app
wails build -platform darwin/arm64 -ldflags "$(sh tools/ldflags.sh)"
```

The package was built twice from the same revision: the first build omitted the ldflags and reported `revision=unknown` (D-9); the delivered build is the stamped one.

## Bundle facts

| Item | Value |
|---|---|
| Bundle | `app/build/bin/Agentic Engineering.app` (not committed; ignored) |
| Executable | Mach-O 64-bit arm64, 82 MB bundle |
| Version | `CFBundleShortVersionString` 1.0.0 |
| Bundle identifier | `com.wails.Agentic Engineering` (D-8) |
| Minimum macOS | 10.13 (CGO flag); only tested on the build machine's macOS |
| Signature | ad-hoc, linker-signed executable, no Team ID, not notarized (notarization was not required) |
| Strict verification | `codesign --verify --deep --strict` FAILS: "code has no resources but signature indicates they must be present" (D-7) |
| Build tags | `desktop`, `wv2runtime.download`, `production` |
| Revision in binary | `035bff08199a2ca92a49149083bfc189f43a6c7a` (stamped) |
| Archive | `AgenticEngineering-darwin-arm64.zip` made with `ditto -c -k --keepParent`, SHA-256 `48857c76ef439eb81073915831a36bf421ffc7ae75a52f08a7c989c5414d3612` |

The checksum applies to that archive. A rebuild is not byte-identical in general (timestamps), so a new build needs a new checksum.

## Smoke tests, packaged binary

| Step | Result |
|---|---|
| Start with a scratch data directory | PASSED. Log: `starting revision=035bff08199a vcsStamped=true go=go1.26.12`; 57 migrations; creates SQLite and DuckDB files, evidence and process directories, lock file |
| Memory and processes at 12 s | about 134 MB resident, 1 child process |
| `integrity_check` on the created database | ok |
| SIGTERM | exits with "Shutting down", no remaining process |
| Launch through LaunchServices (`open -n --env AE_DATA_DIR=...`) | PASSED. One window, database created |
| Quit through an Apple Events quit | did not exit (D-10); SIGTERM ended it with no leftover processes |

## Not verified

Window rendering by screenshot, Cmd-Q and Dock quit, opening an existing (pre-057) database in the packaged app, harness discovery inside the packaged app on a machine without developer tools on `PATH`, Gatekeeper behaviour on a downloaded copy, Intel Macs, other macOS versions.

## Conclusion

The bundle runs on the build machine and shuts down cleanly. It is not ready to hand to another Mac: strict signature verification fails and nothing is notarized.
