# Execution efficiency — commit-centric verification, first increment

Status: implementation candidate for PR #220; Owner acceptance pending.
Baseline: e797dfca. No authenticated native agent inference was started. No
local Go toolchain or complete checkout was available in the editing environment.
The new unit tests and existing CI have not been executed here.

## Objective

Reduce redundant verification, repeated review and unnecessary Lead work without
weakening independent review, repository policy, or engineering-knowledge
TST-04, TST-11, TST-12, REV-03, REV-04, DEL-03 and AUT-04.

## Implemented in this increment

- Reuse the existing runtime-created Git snapshot commits, including for
  NO_COMMITS and native sandboxes that deny Git metadata writes. A snapshot is
  a review checkpoint, not a branch publication or a delivery. No commit-policy
  or Owner-acceptance change.
- Make implementation, revision, review and Lead integration verification
  obligations explicit. An independent reviewer may rely on applicable,
  attributable verification evidence, not unverified handoff claims.
- Sample a worktree's tracked Git tree after an observed successful native
  check (single repository, simple foreground command, bounded three-second
  timeout). Persist the sample with the original command observation. At
  review, compare it with the existing snapshot tree and present matching,
  non-stale assignee observations as candidates, referring to the original
  check and turn. Partial telemetry, mismatching trees, missing samples,
  ambiguous commands and failed checks do not qualify.
- Keep delta review; explicitly prioritize unresolved findings and new risks
  rather than reopening resolved findings without evidence.
- Change Lead guides to avoid redoing independent review and verified checks,
  while retaining integration verification, fresh gates and Owner decisions.
- Count assignee/reviewer verification command observations and exact repeated
  command text in the deterministic execution summary. These are counts of
  observations across the work lineage, **not** proven redundant result-cache
  hits. Existing Tracer tool latency, phase spans and token/cache reporting
  remain the source for timing and usage.

## Limits / follow-up

This is not an automatic verification executor, result cache, or completeness
gate. A completion-time tree sample is not a command-start snapshot, cannot
prove working directory or toolchain identity, excludes ignored files and
cannot establish environment equivalence. A reviewer must establish each
condition independently before relying on evidence; otherwise rerun the
required check or report the blocker. Multi-repository evidence remains
conservative. The runtime must never automatically suppress a command based
on these samples. No paid inference, scheduling or authorization was added.

Structured per-finding identity/status, deterministic command-start and
environment binding, CI evidence import, integration automation and timing
breakdown enhancements remain follow-up work. Keep existing cache, session
continuity and Objective worker; do not introduce another service. Further
prompt compaction must preserve findings and policy context and should be
measured rather than assumed.

## Owner acceptance / benchmark

1. Update hardening/m1-alpha3 without overwriting a dirty local checkout; build
   from the new commit with the existing frontend, Go and macOS checks.
2. Run the new workflow unit tests, existing execution/review evidence tests,
   and normal CI. Example targeted command from app:
   `go test -race ./internal/service/execution/workflow ./tests/execution -run 'Test(CandidateObservation|ReviewEvidence|VerificationActivity|ReviewVerification|RevisionVerification|TheReviewerGetsTheRuntimesTestEvidence|AReviewersOwnRunSettlesAFailedTest)'`.
   This is supplementary, not a replacement for the repository gates.
3. Compare the prior head and this head with the same task, repository,
   model/effort, machine and verification policy. Start with one passing
   implementation, one required revision, then a failure / stale evidence
   case. Use AgentMock first; a real native run needs the Owner's approval.
4. Record actual per-duty turns, observed commands (including repeated command
   text), review rounds, trace tool latency, phase wall time, dependency and
   integration waits, tokens/cache and final quality-gate results. Do not sum
   overlapping spans as critical-path time. Record warm/cold build-cache state.
5. Verify that the reviewer sees the snapshot commit and candidate only when
   matched; no unknown, failed, stale, multi-repository or incomplete evidence
   is treated as proof. The reviewer may choose to rerun when scope or
   environment is uncertain. The final integrated result must meet all gates.
6. Compare verification time against baseline; 40–60% improvement is a target,
   not a measured result. Investigate remaining duplication before changing
   policy or increasing autonomy.

## Rollback

Revert the increment on the PR branch if needed. The optional observation JSON
field is backward-compatible; there is no new table, migration, native
permission, published branch, or mandatory change to existing runtime data.

## Second increment

- Persist server-supplied repository snapshot commit identities in review
  metadata. Optional structured findings use stable IDs, severity, status,
  location, description and evidence. A review cannot approve open blockers,
  omit a previous structured open blocker or downgrade its severity; the
  preceding review is recovered through continued executions. Old text-only
  reviews remain supported when no structured blocker would disappear.
- Match native command start/result IDs before sampling the tracked tree.
  Both event-time samples must match the reviewed tree for a candidate.
  These asynchronous observations still do not certify shell execution,
  working directory, ignored files or external environment. No automatic
  result cache, environment equivalence claim or quality-gate bypass.
- Record native start-to-result event latency for checks where both events
  were observed. Report per-duty totals and coverage in the existing
  deterministic execution summary. Sum may overlap and is not critical path.
- Accepted issue notes remain visible, but do not alone trigger a paid Lead
  follow-up; reviewed, failed, stopped and objective-completion events remain
  actionable. Dependency reconciliation continues in the current worker.
- Unit cases cover finding continuity, blocker approval, check-event timing,
  missing start tree and informational Lead notes. Actual native performance
  and CI for this new increment remain to be verified.

Independent static review: two fallback coding agents reviewed the change
after two native Codex CLI attempts failed during initialization (read-only
filesystem). Findings prompted serialization and one verdict per turn,
runtime-validated review checkpoints, conservative raw command identity,
bounded sample work per turn, overlap invalidation, and denial cleanup.
This is source review only. No native Antra two-agent execution was run.
