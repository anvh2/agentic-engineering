# Local upgrade and rollback of Antra

`app/tools/antra-supervisor.sh` replaces a running Antra with a candidate build and rolls back to a known-good build when the candidate fails. It runs outside Antra, uses no model inference, and keeps its state beside the data directory in `<data dir>.supervisor/` (`state.json`, `events.log`, `backups/`, `failed-*/`).

Run it from a terminal that Antra did not start (not from an agent chat inside Antra, and not from the integrated terminal). Stopping Antra ends every process Antra started, including an agent session that would be running the script.

## Before you start

1. Build the candidate from the exact commit into its own folder, for example a clone or worktree: `cd app && wails build -skipbindings -ldflags "$(tools/ldflags.sh)"`. Keep the bundle you run today as the known-good bundle; never build over it.
2. Let active executions finish, or stop them. The supervisor refuses to upgrade while an execution is `PREPARING`, `RUNNING`, `STOPPING` or `ACCEPTING` unless you pass `--allow-active` (they then end as interrupted and continue later without using an attempt, ADR-019).
3. If the app runs under `wails dev`, the upgrade ends that `wails dev` session: the candidate runs as a standalone app afterwards.

## Upgrade

```
app/tools/antra-supervisor.sh status
app/tools/antra-supervisor.sh upgrade --candidate /path/to/candidate/Antra.app --known-good /path/to/known-good/Antra.app
```

What it does, in order, writing `state.json` after each step:

1. Verifies both bundles (arm64 executable; prints `antra version` of each).
2. Finds the instance that holds `runtime.lock` and stops it with SIGTERM, which runs the application's shutdown path. After 60 seconds it uses SIGKILL and records that; crash recovery then reconciles the executions on the next start. It waits for the orphan-process watcher to end.
3. Backs up the database with SQLite's online backup and checks its integrity (and copies the DuckDB file).
4. Starts the candidate against the same data directory, at most twice. A start is healthy when, without inference: the process holds the runtime lock; the CLI socket accepts a connection (Antra opens it only after its runtime is ready); the schema is not older than before; `antra.log` has no `start issue runtime` error; and for a quiet period (20 seconds) no execution starts, no turn is created and no harness process runs under it.
5. If the backup fails, the candidate is not started: the known-good bundle is started instead. If both candidate attempts fail, it keeps the evidence in `failed-<time>/`, restores the backup when the candidate migrated the database, starts the known-good bundle and checks it the same way. If that also fails it stops, leaves no instance running and keeps the backup.

Exit codes: 0 upgraded; 1 rolled back or safe-stopped; 2 usage; 3 refused before any change.

## Stop

`app/tools/antra-supervisor.sh stop` writes `STOP`: a running upgrade aborts before its next step, and later upgrades refuse until you delete `<data dir>.supervisor/STOP`.

## Limits

- An agent's chat is a child of Antra. After a restart, nothing resumes it on its own (ADR-019); your next message in the same conversation continues its native session when the harness supports it.
- The health check proves readiness and idleness, not that the window paints. Look at the window after an upgrade.
- Tests: `app/tests/supervisor` (upgrade, two failed attempts and rollback, a migrated database restored, an idle turn rejected, active executions and STOP refused, failed backup starts the known-good bundle, failed rollback stops safely), run against a fake Antra executable.
- Verified on 2026-12-25 with real builds on a copy of a production database (schema 59): `ee98873d` to `fa51c0ff` upgraded (graceful stop in 1 second, 208 turns unchanged during the quiet period), and a crashing candidate was rolled back to `ee98873d` after two attempts. That run found the read-only WAL backup failure fixed here.
