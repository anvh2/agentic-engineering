# Data retention policy

> **Planned.** Design only; not implemented. Table names below predate migration 057 (for example `issue_conversation_messages`, reviews as a table); the principles still apply. Current data layout: [database](../architecture/database.md).

Status: design, 2026-12-12. **Nothing is implemented and no data has been deleted.** Implementing it is a separate change that needs the owner's approval. It does not belong on the M1 stabilization branch (PR #168).

## 1. What must survive

Retention never removes information needed for:

- **Attribution.** Which agent, model, role, harness and configuration ran each turn, for which attempt of which issue.
- **Total delivery cost.** The cost of every turn, including failed and stopped attempts, rework, reviews and Director continuations. The M2 benchmark ([#197](https://github.com/anvh2/agentic-engineering/issues/197)) reports cost per accepted outcome including failures. The M2 epic ([#192](https://github.com/anvh2/agentic-engineering/issues/192)) requires unknown costs to stay unknown, never zero (ADR-006).
- **Independent verification and audit.**
  - Each review verdict and its verification text.
  - The approved snapshot and patch.
  - The Director's acceptance.
  - The raw native stream behind each claim.
- **Future management** ([#193](https://github.com/anvh2/agentic-engineering/issues/193) to [#196](https://github.com/anvh2/agentic-engineering/issues/196)).
  - Risk classification and capability matching need history per agent and model: outcome, review rounds, escalations, cost and duration.
  - Adaptive verification needs the evidence that a verdict rested on.

This branch implements none of the M2 features. The policy only keeps the data they will need.

## 2. Inventory

Measured on a copy of the owner's data directory, with 198 turns over 56 executions:

| Data | Where | Size | Per turn | Role |
|---|---|---:|---:|---|
| Ledger: issues, executions, attempts, runs, turns, sessions, participants, objectives, messages, reviews, usage, deliveries | SQLite | about 11 MiB | about 55 KiB | Authoritative history |
| `execution_events` | SQLite | 3.1 MiB (7,560 rows) | 16 KiB | Normalized native events. They are the recovery source for running executions and rebuild the Working activity view. |
| Raw native streams `evidence/trn_*.jsonl` | Files; `turns.log_path` and `log_sha256` | 14.8 MB (198 files) | 75 KB | Exact provider output: the primary audit record |
| Patches `evidence/obj_*.patch` | Files | 1.3 MB (119 files) | | The reviewed and accepted change |
| Knowledge materializations `evidence/knowledge/` | Files | 1.6 MB | | Documents made available to a run. `sessions.context_text` also stores the exact bootstrap. |
| Pre-migration backups `collaboration.sqlite.v*.bak` | Files | 71.7 MiB (13 files, v21 to v39) | | Rollback copy before each schema upgrade, plus the only copy of rows that a later migration removed |
| Observability: spans, requests, tool calls, usage copies | DuckDB | 47 MiB file, 5.2 MiB data | | Derived telemetry; its optimization is deferred |
| Native transcripts and rollouts | `~/.claude`, `~/.codex` | | | Owned by the harnesses; Antra never deletes them |

Growth comes mostly from raw streams and events, about 90 KB per turn, and from backups, one full database copy per schema upgrade.

## 3. Policy

| Class | Data | Rule |
|---|---|---|
| **Permanent** | Ledger tables, `usage`, messages (reviews included), patches | Never deleted automatically. They are small, and attribution, cost and audit depend on them. Deleting one is an explicit Director action per issue, with its own approval. |
| **Hot, then archived** | `execution_events`, raw native streams | Kept as they are while the execution is not terminal, and for 30 days after it becomes terminal (`ACCEPTED`, `STOPPED`, `FAILED`). After that they are archived, not deleted (section 4). |
| **Regenerable** | Knowledge materializations | May be removed 30 days after the execution is terminal. The pack revision and `sessions.context_text` record what was injected. |
| **Rollback** | Pre-migration backups | Keep the two most recent. Also keep each backup taken before a migration that removed rows: v39 (040 removed `tasks`) and v40 (041 and 042 removed redundant tables). Every other backup becomes eligible for deletion after a dry-run report the owner approves. On the owner's data, after the next upgrade writes v40, this keeps v39 and v40 and frees 57.8 MiB (v21 to v38). |
| **Operational** | `processes/`, `process-watcher.log` | Process records are removed when their process ends, as today. The watcher log is rotated at 1 MiB and keeps one previous file. |
| **Deferred** | DuckDB | Decided with the DuckDB optimization. Its usage copies are derived and can be rebuilt from SQLite. |
| **External** | `~/.claude`, `~/.codex` | Not managed. Recovering the tokens of a lost turn reads them (ADR-009), so the policy assumes the harness keeps them. |

## 4. Archiving instead of deleting

For an execution past its hot window:

1. Write `evidence/archive/<execution uid>.jsonl.gz` with its events and raw streams.
2. Store each raw stream's original SHA-256 next to it.
3. Read the archive back and verify the checksums.
4. Record the archive path and digest on the execution.
5. Only then delete its `execution_events` rows and the uncompressed stream files.

An archive is never removed automatically. Raw streams compress to roughly a tenth of their size. Expected total: about 10 KB per turn instead of 90 KB, with nothing lost.

## 5. Prerequisites for implementing it

- **Keep the activity view.** `restoreObservations` rebuilds the activity and commands of every execution from `execution_events` at startup. With no rows, it must keep the bounded view stored in the checkpoint. The merge looks safe, but a test has to show it before any archive.
- **Keep the turn end time.** `InterruptRunningTurns` reads the last event of a running turn. Archiving applies only to terminal executions, so it is unaffected.
- **Report first, then approve.** Retention runs as one job: at startup, or by Director action. It starts with a dry-run report of what would change and how many bytes. It never runs while an execution is in progress and never touches a non-terminal execution.
- **No new tables or duplication.** The archive reference lives on the execution record.

## 6. Decisions needed from the owner

1. Approve the 30-day hot window, or choose another.
2. Approve the backup rule, and the first pruning from its dry-run report.
3. Schedule the implementation after M1 stabilization, together with the reconciliation of the M2 backlog (#192).
