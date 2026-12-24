#!/usr/bin/env bash
# Antra local upgrade supervisor: deterministic, no model inference.
#
# Runs outside the Antra process. It stops the running instance of one data
# directory gracefully, backs up the database, starts a verified candidate,
# checks it without inference and rolls back to a known-good bundle when the
# candidate fails. State and evidence live beside the data directory in
# "<data dir>.supervisor/", never in a bundle or a worktree.
#
#   antra-supervisor.sh status  [--data-dir DIR]
#   antra-supervisor.sh health  [--data-dir DIR]
#   antra-supervisor.sh upgrade --candidate APP --known-good APP [--data-dir DIR]
#                               [--allow-active] [--deadline EPOCH] [--quiet-seconds N]
#   antra-supervisor.sh stop    [--data-dir DIR]   # Owner kill switch: abort before the next step;
#                                                  # later upgrades refuse until STOP is removed
#
# APP is an Antra.app bundle. The data directory defaults to the one Antra
# uses: $AE_DATA_DIR or ~/Library/Application Support/agentic-engineering/v2.
# Exit codes: 0 ok, 1 failed and rolled back or safe-stopped, 2 usage,
# 3 refused by a precondition (nothing was changed).
set -euo pipefail

READY_TIMEOUT=${ANTRA_SUPERVISOR_READY_TIMEOUT:-90}
STOP_TIMEOUT=${ANTRA_SUPERVISOR_STOP_TIMEOUT:-60}
MAX_ATTEMPTS=2

die() { printf 'antra-supervisor: %s\n' "$*" >&2; exit "${2:-1}"; }
usage() { sed -n '2,20p' "$0" | sed 's/^# \{0,1\}//' >&2; exit 2; }

cmd=${1:-}; [[ -n "$cmd" ]] || usage; shift
data_dir=${AE_DATA_DIR:-"$HOME/Library/Application Support/agentic-engineering/v2"}
candidate="" known_good="" allow_active=false deadline=0 quiet=20
while [[ $# -gt 0 ]]; do
  case "$1" in
    --data-dir) data_dir=$2; shift 2 ;;
    --candidate) candidate=$2; shift 2 ;;
    --known-good) known_good=$2; shift 2 ;;
    --allow-active) allow_active=true; shift ;;
    --deadline) deadline=$2; shift 2 ;;
    --quiet-seconds) quiet=$2; shift 2 ;;
    *) usage ;;
  esac
done
[[ "$data_dir" == /* ]] || die "the data directory must be an absolute path" 2
data_dir=${data_dir%/}
db="$data_dir/collaboration.sqlite"
state="$data_dir.supervisor"
mkdir -p "$state/backups" && chmod 700 "$state"
events="$state/events.log"

log() { printf '%s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$*" | tee -a "$events" >&2; }

# checkpoint writes state.json atomically from key=value pairs.
checkpoint() {
  python3 -I - "$state/state.json" "$@" <<'PY'
import json, os, sys, time
path, pairs = sys.argv[1], sys.argv[2:]
try:
    with open(path) as f: data = json.load(f)
except (OSError, ValueError):
    data = {}
for pair in pairs:
    k, _, v = pair.partition("=")
    data[k] = v
data["updated_at"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
tmp = path + ".tmp"
with open(tmp, "w") as f:
    json.dump(data, f, indent=1, sort_keys=True); f.flush(); os.fsync(f.fileno())
os.replace(tmp, path)
PY
}

# sql reads through a normal connection with query_only: a read-only
# connection cannot open a WAL database whose -shm file the stopped
# application removed. A read failure is an error, never an empty answer.
sql() { sqlite3 -cmd 'pragma query_only=1;' "$1" "$2"; }
schema_version() { sql "$1" "select coalesce(max(version),0) from schema_migrations;"; }
active_executions() { sql "$db" "select count(*) from executions where phase in ('PREPARING','RUNNING','STOPPING','ACCEPTING');"; }
turn_count() { sql "$db" "select count(*) from execution_turns;"; }

# instance_pid prints the pid that holds the data directory's runtime lock.
instance_pid() {
  [[ -e "$data_dir/runtime.lock" ]] || return 0
  lsof -t -- "$data_dir/runtime.lock" 2>/dev/null | head -1 || true
}

socket_accepts() {
  python3 -I - "$data_dir/antra-cli.sock" <<'PY'
import socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); s.settimeout(2)
try:
    s.connect(sys.argv[1])
except OSError:
    sys.exit(1)
finally:
    s.close()
PY
}

check_abort() {
  [[ -e "$state/STOP" ]] && { checkpoint phase=aborted reason=stop-file; die "STOP file present: aborted before the next step" 3; }
  if [[ "$deadline" -gt 0 && "$(date +%s)" -ge "$deadline" ]]; then
    checkpoint phase=aborted reason=deadline; die "mission deadline reached" 3
  fi
  return 0
}

executable_of() { printf '%s/Contents/MacOS/Antra' "${1%/}"; }

verify_bundle() {
  local exe; exe=$(executable_of "$1")
  [[ -x "$exe" ]] || die "$1 is not an Antra.app bundle (missing $exe)" 3
  file "$exe" | grep -q 'arm64' || die "$exe is not an arm64 executable" 3
  # The bundle answers "antra version" through its CLI shim name without a
  # running app; this proves the binary loads and shows its build stamp.
  local tmp; tmp=$(mktemp -d); ln -s "$exe" "$tmp/antra"
  "$tmp/antra" version 2>&1 | head -1; rm -rf "$tmp"
}

# stop_instance ends pid gracefully (SIGTERM runs the application's shutdown
# path) and waits for its orphan watcher, so no owned process survives.
stop_instance() {
  local pid=$1 forced=false
  [[ -n "$pid" ]] || return 0
  log "stop instance pid=$pid (SIGTERM)"
  kill -TERM "$pid" 2>/dev/null || true
  for _ in $(seq 1 "$STOP_TIMEOUT"); do kill -0 "$pid" 2>/dev/null || break; sleep 1; done
  if kill -0 "$pid" 2>/dev/null; then
    forced=true; log "instance pid=$pid ignored SIGTERM for ${STOP_TIMEOUT}s; SIGKILL (crash recovery will reconcile)"
    kill -KILL "$pid" 2>/dev/null || true; sleep 1
  fi
  for _ in $(seq 1 30); do pgrep -f -- "--watch-native-processes $data_dir\$" >/dev/null 2>&1 || break; sleep 1; done
  [[ -z "$(instance_pid)" ]] || die "the runtime lock is still held after stopping pid $pid" 1
  checkpoint last_stop_pid="$pid" last_stop_forced="$forced"
}

launch() {
  local app=$1 exe; exe=$(executable_of "$app")
  log "launch $exe"
  AE_DATA_DIR="$data_dir" nohup "$exe" >>"$state/app-output.log" 2>&1 </dev/null &
  local pid=$!
  disown "$pid" 2>/dev/null || true
  checkpoint running_pid="$pid" running_app="$app"
  printf '%s' "$pid"
}

# healthy checks a launched instance without inference: alive, holding the
# lock, serving the CLI socket (published only after the runtime is ready),
# schema not older than before, no runtime start error, and a quiet period
# in which no execution starts and no turn is created.
healthy() {
  local pid=$1 schema_before=$2 turns_before log_mark=$3
  local ready=false
  for _ in $(seq 1 "$READY_TIMEOUT"); do
    kill -0 "$pid" 2>/dev/null || { log "health: pid $pid exited"; return 1; }
    if [[ "$(instance_pid)" == "$pid" ]] && socket_accepts; then ready=true; break; fi
    sleep 1
  done
  $ready || { log "health: not ready within ${READY_TIMEOUT}s"; return 1; }
  local schema_after; schema_after=$(schema_version "$db")
  [[ "$schema_after" -ge "$schema_before" ]] || { log "health: schema went back ($schema_before -> $schema_after)"; return 1; }
  if tail -n +"$log_mark" "$data_dir/antra.log" 2>/dev/null | grep -q 'level=ERROR msg="start issue runtime'; then
    log "health: start issue runtime error in antra.log"; return 1
  fi
  turns_before=$(turn_count)
  local active_before; active_before=$(active_executions)
  sleep "$quiet"
  kill -0 "$pid" 2>/dev/null || { log "health: pid $pid exited during the quiet period"; return 1; }
  [[ "$(turn_count)" == "$turns_before" ]] || { log "health: a turn was created without an Owner or Lead action"; return 1; }
  [[ "$(active_executions)" -le "$active_before" ]] || { log "health: an execution started by itself"; return 1; }
  if pgrep -P "$pid" -f 'claude-agent-acp|codex' >/dev/null 2>&1; then
    log "health: a harness process runs under the idle instance"; return 1
  fi
  log "health: ok pid=$pid schema=$schema_after turns=$turns_before"
  checkpoint schema_version="$schema_after"
}

# rollback starts the known-good bundle after a failure that happened once
# the previous instance was stopped. It restores the backup only when the
# database schema changed, and keeps the evidence of the failure.
rollback() {
  log "rolling back to the known-good bundle: $1"
  checkpoint phase=rolling-back reason="$1"
  local failed; failed="$state/failed-$(date -u +%Y%m%dT%H%M%SZ)"
  mkdir -p "$failed"
  cp -p "$state/app-output.log" "$failed/" 2>/dev/null || true
  tail -n 400 "$data_dir/antra.log" >"$failed/antra.log.tail" 2>/dev/null || true
  local schema_now; schema_now=$(schema_version "$db") || schema_now=unreadable
  if [[ "$schema_now" != "$schema_before" ]]; then
    [[ -n "${backup:-}" && -f "$backup" ]] || { checkpoint phase=safe-stopped result=no-backup failed_evidence="$failed"; die "the schema is $schema_now (was $schema_before) and there is no backup; nothing was started" 1; }
    # The candidate migrated the database; the known-good build refuses a
    # newer schema. Keep the migrated files as evidence, restore the backup.
    for f in "$db" "$db-wal" "$db-shm"; do [[ -e "$f" ]] && mv "$f" "$failed/"; done
    cp -p "$backup" "$db"
    log "restored the database backup (schema was $schema_now); the changed copy is kept in $failed"
  fi
  local mark old; mark=$(($(wc -l <"$data_dir/antra.log" 2>/dev/null || echo 0) + 1))
  old=$(launch "$known_good")
  if healthy "$old" "$schema_before" "$mark"; then
    checkpoint phase=rolled-back result=rolled-back failed_evidence="$failed"
    log "rollback complete: known-good pid=$old; evidence in $failed"
    exit 1
  fi
  stop_instance "$old"
  checkpoint phase=safe-stopped result=rollback-failed failed_evidence="$failed"
  log "rollback failed; no instance is running. Backup ${backup:-none} and evidence $failed are preserved"
  exit 1
}

case "$cmd" in
status)
  pid=$(instance_pid)
  printf 'data dir:   %s\ninstance:   %s\nschema:     %s\nactive:     %s executions\nturns:      %s\nsocket:     %s\nstate:      %s\n' \
    "$data_dir" "${pid:-none}" "$(schema_version "$db" || echo '?')" "$(active_executions || echo '?')" "$(turn_count || echo '?')" \
    "$(socket_accepts && echo serving || echo closed)" "$state/state.json"
  [[ -n "$pid" ]] && ps -o pid=,etime=,command= -p "$pid" | cut -c1-200
  [[ -f "$state/state.json" ]] && cat "$state/state.json"
  ;;
health)
  pid=$(instance_pid); [[ -n "$pid" ]] || die "no instance holds $data_dir/runtime.lock" 1
  healthy "$pid" "$(schema_version "$db")" "$(($(wc -l <"$data_dir/antra.log" 2>/dev/null || echo 0) + 1))"
  ;;
stop)
  touch "$state/STOP"; log "STOP requested by the Owner"
  checkpoint phase=stopped-by-owner
  ;;
upgrade)
  [[ -n "$candidate" && -n "$known_good" ]] || usage
  candidate=$(cd "$candidate" && pwd -P); known_good=$(cd "$known_good" && pwd -P)
  [[ "$candidate" != "$known_good" ]] || die "the candidate and the known-good bundle must differ" 3
  [[ ! -e "$state/STOP" ]] || die "the Owner stopped supervision ($state/STOP); remove that file to allow upgrades" 3
  check_abort
  log "upgrade requested: candidate=$candidate known_good=$known_good"
  log "candidate: $(verify_bundle "$candidate")"
  log "known-good: $(verify_bundle "$known_good")"
  [[ -f "$db" ]] || die "no database at $db" 3
  active=$(active_executions)
  if [[ "$active" != 0 && "$allow_active" != true ]]; then
    die "$active execution(s) are active; let them reach a checkpoint or stop them, or pass --allow-active" 3
  fi
  pid=$(instance_pid)
  schema_before=$(schema_version "$db")
  checkpoint phase=quiescing candidate="$candidate" known_good="$known_good" data_dir="$data_dir" \
    previous_pid="${pid:-}" schema_before="$schema_before" active_at_freeze="$active" restarts=0
  check_abort
  stop_instance "$pid"

  # The application is stopped: a normal connection makes a consistent copy.
  candidate_backup="$state/backups/collaboration-$(date -u +%Y%m%dT%H%M%SZ).sqlite"
  if ! sqlite3 "$db" ".backup '$candidate_backup'" || [[ "$(sqlite3 "$candidate_backup" 'pragma integrity_check;')" != ok ]]; then
    rollback "the database backup failed or is not intact; the candidate was not started"
  fi
  backup=$candidate_backup
  if [[ -f "$data_dir/observability.duckdb" ]]; then cp -p "$data_dir/observability.duckdb" "$backup.duckdb"; fi
  checkpoint phase=backed-up backup="$backup"
  log "backup: $backup (integrity ok, schema $schema_before)"

  for attempt in $(seq 1 "$MAX_ATTEMPTS"); do
    check_abort
    mark=$(($(wc -l <"$data_dir/antra.log" 2>/dev/null || echo 0) + 1))
    checkpoint phase=starting-candidate restarts="$attempt"
    new=$(launch "$candidate")
    if healthy "$new" "$schema_before" "$mark"; then
      checkpoint phase=running-candidate known_good="$known_good" result=upgraded
      log "upgrade complete: candidate pid=$new (attempt $attempt)"
      exit 0
    fi
    log "candidate attempt $attempt failed"
    stop_instance "$new"
  done

  rollback "the candidate failed $MAX_ATTEMPTS attempts"
  ;;
*) usage ;;
esac
