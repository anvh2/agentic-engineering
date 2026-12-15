# AEP-28 usage accounting and tracer accuracy (2026-12-12)

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Investigation of the token figures of AEP-28 attempt 1 (delivered as PR #200: one 9-line Markdown file). The stored figures were reconciled against the native evidence. No native inference was run; the validation replays the recorded files.

## Evidence used

| Source | What it holds |
|---|---|
| Turn log `trn_6xshcpsf6fkbupcl` (Claude Code 2.1.332, `claude-sonnet-5-5`, session `a1f3c825-…`) | The stream-json events of the implementer turn |
| Claude transcript `~/.claude/projects/…/a1f3c825-….jsonl` | Each request's final usage; later lines are an interactive `/context` the owner ran |
| Turn log `trn_hda2lzi2iwmtj5rx` (Codex 0.174, `gpt-5.6-luna`, thread `01a26886-…`) | The `codex exec --json` events of the reviewer turn |
| Codex rollout `~/.codex/sessions/2026/12/12/rollout-…-01a26886-….jsonl` | One `token_usage_record` per model response |
| Owner SQLite `usage_records` 188 and 189, DuckDB trace 3702 | What the app stored and what the Tracer read |

## Findings

The turn totals are correct. Nothing is counted twice and nothing is lost.

| | Uncached input | Cache read | Cache write | Output | Turn total | Requests | Largest request prompt |
|---|---:|---:|---:|---:|---:|---:|---:|
| Claude (stored = native result) | 6 | 66,153 | 34,896 | 756 | 101,811 | 3 | 34,898 |
| Codex (stored = native turn.completed) | 39,906 | 457,856 | 0 | 3,886 (1,711 reasoning included) | 501,648 | 16 | 37,213 |
| Execution | | | | | 603,459 | 19 | 37,213 |

The 603,459 tokens are cumulative: each model request reads its whole context again, mostly from the cache (86% of the total is cache reads). No single request carried more than 37,213 tokens. The Claude `/context` figure of about 37.5k to 43.8k is an estimate made in a later interactive resume of the session, with a different tool set. The API-reported prompts of the headless turn were 31,647, 34,510 and 34,898. The Antra bootstrap was 14,201 bytes (about 3.5k tokens). The native system prompt and tools make up most of each request.

The accuracy defects were in per-request evidence and in how the figures were presented:

1. **Claude per-request output was understated.** A stream-json `assistant` event carries the output count generated so far, so the `model.request` events recorded 8, 16 and 315. The transcript, and Claude's own `api_request` telemetry, show 139, 302 and 315 (756 in total). The events were still labelled `OBSERVED`.
2. **Codex had no per-request evidence.** `codex exec --json` reports only the turn total. The persistent app-server path that produced `request.observed` was removed with ADR-015 (3d783b3), and its consumers stayed. The Tracer therefore showed "3 observed requests" (Claude's) beside the 603,459 total, and Codex's peak context was NULL.
3. **The presentation mixed the measures.** The Execution tab called the summed processed input "Input tokens" and showed no context size, and the Tracer called it "Total tokens".

## Changes

- **Ingestion, Codex:** the rollout scan reads the `token_usage_record` entries of the latest top-level turn. It checks that each one advances the turn's recorded total by exactly its own usage, counts the native tool calls each response requested, and reports them as `request.observed` events (source `codex-rollout`). When the records cover the whole turn, they also set the turn's peak context. With no or broken records, nothing is invented: the requests stay unavailable and the peak stays unknown.
- **Ingestion, Claude:** the stream follows the session transcript, reading appended complete lines only. Before the first event of a new main-thread request, and after the process exits, it emits `request.final` with each finished request's final output (source `claude-transcript`). `model.request` carries `output_evidence` `FINAL` or `STREAM_LOWER_BOUND`.
- **UI:** summaries (Execution tab, Usage & Cost, Tracer) lead with non-cache-read tokens (uncached input + cache creation + output), peak request context, cache hit rate and estimated cost. Cumulative processed tokens stay as a secondary header figure and in the detailed usage, explained as context processed again on every request and not subscription quota consumption. The Tracer waterfall shows input excluding cache reads and output per agent turn and model request; a parent shows its aggregate, muted while expanded so it reads as a subtotal of the rows below, and a step without native usage evidence (a command, a tool call) shows none. Lower-bound outputs are marked ≥. The span inspector stays closed until a step is selected.

Rows already stored are immutable and were not rewritten. AEP-28's trace keeps its 3 Claude request events with streamed outputs (the Tracer notes that these can be lower than the final output), and Codex's per-request evidence is unavailable for it.

## Validation

- Replaying the real AEP-28 files through the new code gives 16 Codex requests, all reconciled, summing to 501,648 with a peak of 37,213; and Claude outputs of 139, 302 and 315, summing to the turn's 756, with a peak of 34,898.
- Regression tests: `internal/external/agent/request_usage_test.go`, using a sanitized AEP-28 rollout fixture (IDs and counters only) and the AEP-28 counters, and `TestRequestTracerMarksWhetherOutputIsFinal`.
