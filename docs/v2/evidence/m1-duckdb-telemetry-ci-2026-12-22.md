# M1 CI fix: DuckDB telemetry rejected `launch.effective` (2026-12-22)

PR #220, branch `hardening/m1-alpha3`, from `aae5c260` (merge of PR #236). No paid inference, native session, restart, merge or tag was used. Test evidence below is local (macOS, Go 1.26.12) until the exact-head GitHub Actions section is filled in.

## 1. The failure

At `aae5c260` the workflows **CI** (`50457344234`) and **DuckDB integration** (`50457344242`) failed in eight DuckDB-backed `tests/execution` tests with `telemetry persistence incomplete: N failed, 0 abandoned, 0 dropped`, some adding `telemetry metadata key is not allowed`. The previous head `aaa96acf` was green; `macOS alpha release` at `aae5c260` was green (it does not run these tests).

## 2. Root cause

`a68026d2` (PR #236, "Settings: native harness control") added a `launch.effective` span event to every Working turn (`workflow/turn.go`) carrying `fingerprint`, `isolation` and, when a harness cannot enforce saved skill exclusions, `unenforced_skill_exclusions`. The DuckDB store validates event attributes against a closed allowlist (`allowedAttributeKeys`, `internal/store/duckdb/validate.go`) and an identifier alphabet for values (`A-Za-z0-9._:/,-`). The change failed both rules:

1. **Keys not allowed.** `fingerprint`, `isolation` and `unenforced_skill_exclusions` were not on the allowlist.
2. **Value not an identifier.** `LaunchConfig.Fingerprint()` joins its parts with `+` (`NATIVE+isolation:STRICT/1`), and `+` is outside the alphabet. This one would have surfaced as soon as the keys were allowed.

The store rejects the whole batch, so the span batch of the turn was counted as `failed`. The recorder did what it is designed to do: a healthy run is reported incomplete rather than silently losing a record. The in-memory sink used by the untagged suites has no such validation, which is why only the `duckdbintegration` jobs caught it. Reproduced locally with `go test -race -tags duckdbintegration -run TestATurnLimitAndItsCauseAreTracedInDuckDB ./tests/execution` (`1 failed`).

## 3. The fix

| File | Change |
|---|---|
| `app/internal/service/execution/workflow/launch_evidence.go` (new) | `launchEvidence(launch)` builds the event attributes. The fingerprint is emitted as `launch_fingerprint` with `+` mapped to `,` (one to one: no part contains a comma). `LaunchConfig.Fingerprint()` is **unchanged**: it is the session identity the ACP pool key, resume check and chat scope compare. |
| `app/internal/service/execution/workflow/turn.go` | Uses `launchEvidence`; drops the now unused `cmp` import. |
| `app/internal/store/duckdb/validate.go` | Allowlists exactly `launch_fingerprint`, `isolation`, `unenforced_skill_exclusions`. The value alphabet, length limits and the 64-key limit are untouched. |

The metadata safety validation is not weakened: no wildcard key, no wider alphabet, no error suppression, no change to the recorder's accounting. Evidence stays complete: nothing is dropped to make the batch pass.

## 4. Regression tests

| Test | What it proves |
|---|---|
| `workflow/launch_evidence_test.go` `TestLaunchEvidenceIsTelemetrySafeForEveryLaunchShape` | For Claude (optimized, lean, with exclusions) and Codex (native, with unenforced exclusions) every attribute value is within the telemetry alphabet and length, the fingerprint maps back to `Fingerprint()` exactly, and `unenforced_skill_exclusions` appears only when something is unenforced. |
| `workflow/launch_evidence_test.go` `TestLaunchEvidenceNamesTheIsolationOnlyClaudeCarries` | `STRICT/1` for Claude, `NATIVE_DEFAULTS` for Codex. |
| `duckdb/validate_test.go` `TestLaunchEffectiveAttributesAreAdmitted` | The three keys are admitted; the raw `+` fingerprint is still rejected (documents why the producer maps it). |
| `tests/execution/tracing_test.go` (extended) `TestExecutionTraceThroughTheRealOrchestrationInDuckDB` | Against real DuckDB, every `agent.turn` has exactly one persisted `launch.effective` event with a non-empty `launch_fingerprint` and `isolation`. |

The eight originally failing tests now pass unchanged (no assertion was touched): `TestRevisionKnowledgeSelectionUsesCurrentTurnInLogAndTraceDuckDB`, `TestDirectorMessageAfterReviewKeepsTelemetryCompleteDuckDB`, `TestCodexRequestsPersistAndAcceptanceFinalizesTheTraceInDuckDB`, `TestRequestToolCompactionAndEffortEvidencePersistInDuckDB`, `TestRound2ContextEvidenceSurvivesRealDuckDBWithoutPromptText`, `TestExecutionTraceThroughTheRealOrchestrationInDuckDB`, `TestATurnLimitAndItsCauseAreTracedInDuckDB`, `TestPartialUsageAgreesBetweenSQLiteAndDuckDB`. Healthy runs show `Dropped == 0`, `Failed == 0`, `Abandoned == 0`.

## 5. Local verification (executed)

| Check | Result |
|---|---|
| `go test -race -count=1 ./internal/store/duckdb ./internal/service/execution/workflow` | pass |
| `go test -race -count=1 -tags duckdbintegration -run DuckDB ./tests/execution` (CI command) | pass (61 s) |
| `go test -race -count=1 -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` (CI command) | pass |
| `go vet ./...`; `-tags integration ./tests/collaboration`; `-tags nativeacceptance ./tests/...`; `-tags agentmock . ./cmd/... ./tests/mockisolation` | clean |
| `go test -race -count=1 -tags agentmock ./tests/mockisolation` and `-run Mock ./cmd/` | pass |
| `go test -race -count=1 ./...` | 46 packages pass; `tests/execution` hit Go's default 10 min per-package timeout on this Mac (not an assertion failure; CI runs with `-timeout 45m`), so it was rerun with CI's timeout, see section 6 |
| `gofmt -l` on changed files | clean |

Frontend untouched; `npm run typecheck` / `build` were not rerun (nothing under `app/frontend` changed).

## 6. `tests/execution` with CI's timeout

`go test -race -count=1 -timeout 45m -tags integration ./tests/execution` (the CI shard flags) passed: `ok ... tests/execution 1324.807s`. The slow wall time is this Mac under `-race`; the default 10 min timeout is why the first `./...` run reported the package as failed. The other 46 packages of `./...` passed in that run.

## 7. QA findings after this fix

Nothing below was re-derived by running a model. "Verified" means a named test passes at this head (the untagged suites including `tests/qa`, `tests/execution`, `external/workspace`, `external/agent`, `tests/chat`, `tests/mockisolation` pass).

### FIXED AND VERIFIED

| ID | Evidence |
|---|---|
| This CI failure (telemetry metadata) | Section 4 and 5. |
| QA-009 sibling and cross-repository references | `workspace` tests, `tests/execution/workspace_siblings_test.go`, `tests/qa` reproducer (untagged). Links point at the canonical checkout, or at the issue worktree when the sibling is in scope. |
| QA-019 vendored Go modules | `workspace/gowork_test.go`; `tests/qa` `TestQA019IssueGoWorkKeepsVendoredModulesBuilding`. No issue `go.work` is written for vendored modules or when `GOFLAGS` sets `-mod`. |
| QA-021 session fingerprint expectation | `91e42d14` is on the branch; `tests/mockisolation` passes at this head with `-tags agentmock`. |
| Static isolation, fingerprints, skill exclusions, permissions, session reuse | `external/agent`, `acpclient`, `tests/chat`, `tests/mockisolation`: `STRICT/1` is the default, the fingerprint is in the pool key and chat scope, a changed fingerprint starts a new native session, mandatory permission and sandbox controls are not exclusions. Tests only. |
| Repository unlink and execution guards | Existing guard (`cf1404c1`), store, service and QA-006 tests pass. |

### OPEN, ACCEPTED LIMITATION (Owner decision recorded in the traceability matrix)

| ID | Limit |
|---|---|
| QA-018 / D-6 | Worktrees live in `<repo>/.worktrees/` while an issue is open. They are removed after a delivery that preserves the reviewed snapshot, and the Execution Log names the Jest/Vitest setting that keeps them out. Jest/Vitest run from the canonical checkout can still collect them while an issue runs or after plain Accept / Keep isolated. Moving worktrees is the Owner's call. |
| R-01, R-02 | Per-role MCP and Claude plugin exclusion deferred; no native evidence. |
| D-1 | Network and private dependencies stay offline-by-default with warnings. |

### OPEN, RELEASE BLOCKER

None found by this review at this head. Release itself remains blocked on Owner items (E-01): signing secrets (D-02), entitlements, and native acceptance on macOS.

### UNVERIFIED, REQUIRES OWNER ACCEPTANCE

| Item | Why |
|---|---|
| Authenticated native Claude/Codex E2E, including `-tags nativeacceptance` | Needs paid inference; only `go vet` was run. |
| Historical context figures (Claude CLI greeting 24,195 to 9,653 tokens; Antra Direct Chat 26,000 to 11,458; static first-turn overhead about 2,541 to about 101) | Reported by earlier rounds, not re-measured here. |
| Cancellation, quota and concurrent-agent attribution, orphan processes against real harnesses | No native evidence. The mock-driven lifecycle tests (`tests/recovery`, `tests/core`, `tests/execution`) pass; real CLIs were not exercised. |
| Direct Chat Tracer / Session Monitor consistency in the real WebView | Projection tests and the jsdom scenario pass; the macOS WebView is not exercised. |
| Optimized-mode quality | No independent graded run. |
| macOS packaging and WebView behavior | `macOS alpha release` was green at `aae5c260` (package job); native behavior is Owner acceptance. |

## 8. Exact-head GitHub Actions

| Head | Workflow | Result |
|---|---|---|
| `aae5c260` (before the fix) | CI `50457344234`, DuckDB integration `50457344242` | **failure**, the eight tests above |
| `a9a4902f` (this fix) | CI `51101903512`, DuckDB integration `51101903492` | **cancelled**, superseded by the Owner's next UI push; not a failure |
| `65d62d69` (fix + Owner UI commits) | DuckDB integration `51104328356` | **success** (the workflow that runs the eight failing tests) |
| `65d62d69` | CI `51104328327`, macOS alpha release `51104328419` | **cancelled**, superseded by the next Owner push |
| `ff1662cb`, `a8d5626f` | CI and DuckDB integration | superseded again while running |

**No head containing the fix has had a complete CI run**: while this was written the branch received a new push roughly every 10 minutes (`d4099af0` to `a8d5626f`, frontend-only UI commits by the Owner), and each push cancels the run in flight. These are cancellations, not failures, and no remediation cycle was spent. The fix commit is an ancestor of every later head. The frontend commits that arrived during this work were not authored or verified here; the frontend job of an uncancelled CI run is their only gate. A full CI result needs a head that stays unchanged for the length of one CI run (the race shards and macOS jobs).

## 9. Remaining Owner acceptance steps

1. Review the CI at the exact head (section 8) and merge PR #220 when satisfied. It was not merged here.
2. Run the native acceptance on the Mac (`-tags nativeacceptance`, or the manual checklist in the traceability matrix) under the Owner's own budget.
3. Decide D-1, D-2 (signing), D-3, D-4 and D-6.

## 10. Verdict

**CONDITIONAL GO** for the M1 hardening scope.

- *Why not NO-GO:* the CI failure is diagnosed to its exact cause (rejected keys and a `+` in a value), fixed in production code without weakening validation, covered by producer, validator and real-DuckDB tests, and all eight failing tests pass locally and in GitHub's DuckDB integration job at `65d62d69`. The full local race suite passes (46 packages, plus `tests/execution` at CI's timeout). No release-blocking finding is open.
- *Conditions:* (1) a complete green CI run on a settled head (none exists yet, see section 8); (2) the Owner acceptance steps of section 9 and the UNVERIFIED rows of section 7, none of which this review can certify without native inference.
