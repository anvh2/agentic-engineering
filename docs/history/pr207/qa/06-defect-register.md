# 6. Defect register

> **Historical** (dated 2026-12-14, PR #207 head `035bff08`). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Severity: P0 blocks use, P1 breaks a core guarantee, P2 degrades behaviour or distribution, P3 minor or tooling. Revision verified: `035bff08199a2ca92a49149083bfc189f43a6c7a`.

| ID | Sev | Status | Group | Finding | Root cause | Fix and regression |
|---|---|---|---|---|---|---|
| D-1 | P1 | FIXED | D | Data race between `Stop` and the worker. `go test -race` failed on a stop right after start; stress group 2 iteration 007 failed. | `execute` and `work` read the execution row without the service lock while `Stop` and `persistLocked` wrote it. | Fields are read under `s.mu` (`workflow.go`, `worker.go`). Regression: `TestStopRightAfterStartDoesNotRaceTheWorker` (30 iterations, red before, green after) and stress groups 2 and 3. |
| D-2 | P1 | FIXED | D | Data race, 6 of 30 iterations of stress group 3 in the first run. | `persistLocked` replaced the whole execution row and attempt, racing with unlocked reads in prepare. | Only `Version`, `UpdatedAt` and the attempt fields the store changes are updated (`state.go`). Regression: stress group 3 (30 of 30 passed after) and the stop-after-start test. |
| D-3 | P2 | FIXED (commit `24637e41`) | D | ~30 acceptance and execution tests failed under `-race`. | The snapshot copied whole members while preflight wrote `searchPath` and `model`. | `agentRef` reads only the needed fields (`view.go`). Regression: the existing acceptance and execution suites under `-race`. |
| D-4 | P2 | FIXED | D, G | A provider usage limit appeared as a generic "the native turn failed" with no hint to wait. Found by native T1 (Codex reviewer). | The failure classifier had no case for usage or rate limits. | `agent.ProviderLimited` plus `IssueProviderLimited` with a message that names the cause. Regression: `TestProviderLimited`, strengthened `TestE2E14NativeFaults`. Not re-run natively (the limit cannot be triggered on demand). |
| D-5 | P3 | FIXED | QA tooling | File descriptor counter returned -1 on macOS. | Listing `/dev/fd` is not supported there. | Probe descriptors with `fcntl`. |
| D-6 | P3 | FIXED (QA-owned) | QA tooling | Hidden slug test failed an approved native result. | The test's `taken` set did not include the cut form of the base, so the specification allowed `ab-c`. | Test corrected and validated against the reference and the agent code. Recorded in the native report with both results. |
| D-7 | P2 | OPEN | I | The bundle fails `codesign --verify --deep --strict`: "code has no resources but signature indicates they must be present". The only signature is the linker's ad-hoc one on the executable. | The Wails bundle is not signed as a bundle. | None. Needs a signing step (ad-hoc at least, Developer ID for distribution). Does not stop launching on the build machine; downloaded copies will be quarantined by Gatekeeper. |
| D-8 | P3 | OPEN | I | `CFBundleIdentifier` is `com.wails.Agentic Engineering` (generic, contains a space). | Wails default. | None. Set a proper reverse-DNS identifier before distribution. |
| D-9 | P3 | OPEN | I | A plain `wails build` shows `revision=unknown vcsStamped=false`; only `-ldflags "$(sh tools/ldflags.sh)"` stamps the revision. | The stamp is a manual build step. | None. Verified: a stamped build reports `revision=035bff08199a vcsStamped=true`. Recommend wiring the flag into the project's build command. |
| D-10 | P3 | OPEN, cause unverified | I | An Apple Events `quit` sent to the packaged app did not end it; it exited only on SIGTERM (graceful: "Shutting down"). | Not investigated. | None. Check Cmd-Q and Dock quit by hand. |
| D-11 | P3 | OPEN | tooling | `go test -race ./...` with the default 10-minute timeout timed out for `internal/store/sqlite` and `tests/execution` under parallel load. | The suites are long under the race detector. | Passes with `-timeout 30m` or more; AGENTS.md should say so. |
| O-1 | info | BY DESIGN | F | Codex reports no cost, so a hard budget fails closed for a Codex turn, and the reviewers' costs read as unknown. | Harness limitation. | Documented in the value assessment. |
| O-2 | info | OPEN | C | Codex reviewer conversations carry a system note that its command evidence is partial. | Harness event coverage. | None. |

No open P0 or P1. Open P2: D-7 (distribution only).
