# Containment of native processes without an application restart

> **Historical** (dated 2026-12-12). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Status: option B APPROVED by the owner and IMPLEMENTED, 2026-12-12 (#189).

## As implemented

- At start, after the cleanup of an earlier run, the application starts its own binary with `--watch-native-processes <data directory>` (`agent.StartOrphanWatcher`, `cmd/collaboration.go`). It keeps the write end of the watcher's pipe and closes it last at shutdown.
- The watcher (`agent.WatchOrphans`) blocks on the pipe without polling. At end of file it waits up to 10 seconds for the application to leave the process table, runs `EndOrphans`, appends one JSON line to `process-watcher.log` in the data directory and exits. The whole cleanup is bounded to one minute.
- The line records the application's identity, whether it was gone, how many processes were signalled and any error. After a normal shutdown it reads `"ended":0`.
- Verified without inference, with owned processes only: `TestWatcherEndsTheTreesOfAKilledApplication` kills an application with a harness and a detached command and does not restart it; both end, a bystander survives, the lock is free and the record is removed. Since that harness and command would keep the pipe open if they had inherited it, the test also proves they did not. `TestWatcherLeavesARunningApplicationAlone` closes the pipe of a running application; nothing is ended and its record stays. A killed watcher leaves the cleanup to the next start, which `TestEndOrphansAfterACrash` covers.
- In the owner's development build the watcher ran in its own session and reported the restart of the previous build with nothing to end.

The proposal follows unchanged.

## Problem

When the application is killed (`SIGKILL`, crash, forced logout), the native Claude or Codex process of a running turn and the commands it started keep running. macOS does not end a child when its parent dies.

Today they are ended only at the next start: `agent.RecordProcesses` writes each process tree to disk while a turn runs, and `agent.EndOrphans` ends what a dead application recorded. Until somebody starts the application again, an orphan can go on using quota, write to the issue's worktree and hold ports.

What is already safe without this proposal:

- The turn is marked interrupted, its credential is revoked and the orphan cannot hand over, review or accept anything.
- A retry does not start while an orphan holds the workspace lease.
- The tokens the harness recorded for the lost turn are recovered at the next start as a lower bound (ADR-009).

## Options

| Option | Ends orphans without a restart | Cost and risk |
| --- | --- | --- |
| A. Keep the cleanup at the next start | No | None. The exposure lasts until the next start. |
| B. One watcher process per application | Yes, within seconds | One small extra process. Reuses the records and `EndOrphans`. |
| C. A supervisor between the application and every turn | Yes | Touches how every harness is launched, and its signals, streams and exit codes. Most code, most risk. |
| D. A `launchd` job that sweeps periodically | Yes, within its interval | Installs something in the owner's account that outlives the application and must be updated and removed. |
| E. Ask the operating system to end the children | Not on macOS | Linux has `PR_SET_PDEATHSIG`; macOS has no equivalent. |

## Recommendation: B

The application starts its own binary once in a watcher mode and keeps the write end of a pipe open. The watcher does one thing:

1. It blocks on the pipe. The kernel closes the pipe when the application ends for any reason, `SIGKILL` included, so there is no polling and no heartbeat to misjudge.
2. On end of file it runs the existing `EndOrphans` on the record directory, then exits.

A normal shutdown ends its turns first and removes their records, so the watcher then finds nothing to do.

### Process identity and safety

- The rules of `EndOrphans` stay unchanged: a process is ended only when both its ID and its start time match a record, or when it descends from such a process. A reused process ID never matches.
- A tree whose application still runs is left alone, so a second application, or one that was restarted quickly, is not affected.
- The watcher never searches by name, command line or directory. The owner's own `claude` and `codex` sessions are never candidates.
- The pipe must not be inherited by native children, or it would stay open after a crash. Go opens pipes close-on-exec; a test must prove it.
- The watcher leads its own session, so a signal to the application's process group does not end it as well.

### Failure modes

| Failure | Result |
| --- | --- |
| The watcher cannot start, or is killed | As today: the next start cleans up. The application reports it and goes on. |
| The application hangs but does not die | The pipe stays open and nothing is ended. Stop and turn limits remain the answer. |
| The application restarts while the watcher is cleaning | Both use the same identities. Ending an ended process does nothing; the record removal must tolerate a missing file. |
| A command left its process group and started after the last scan | It is not in the record and survives, as today. |
| Power loss or a system crash | No process survives, so there is nothing to contain. |

### Verification before it could be accepted

Deterministic and without inference, with owned processes only: kill an application that has a fake harness with a detached command, do not restart it, and check that both end; check that an unrelated process, a second running application and a process with a reused ID survive; kill the watcher and check that the next start still cleans up.

## Decision needed

Approve option B for implementation, or keep option A and accept that orphans run until the next start. Until then the behavior is option A.
