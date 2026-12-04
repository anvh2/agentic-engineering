#!/usr/bin/env python3
"""Observe one authorized execution read-only; never starts inference or writes DB."""
import argparse
import datetime
import json
import os
import pathlib
import sqlite3
import time

TERMINAL = {"IN_REVIEW", "ACCEPTED", "FAILED", "STOPPED", "INTERRUPTED"}


def snapshot(connection, uid):
    row = connection.execute(
        "SELECT phase, version, checkpoint, created_at, updated_at FROM executions WHERE uid = ?", (uid,)
    ).fetchone()
    if row is None:
        raise ValueError("execution UID was not found")
    phase, version, checkpoint, started, updated = row
    view = json.loads(checkpoint).get("view", {})
    runs = [{key: run.get(key) for key in (
        "turnId", "purpose", "state", "startedAt", "endedAt", "harness", "context", "usage", "evidenceSha256"
    )} for run in view.get("runs", [])]
    # Persist only allowlisted measurements and evidence hashes, never messages,
    # prompts, repository paths, credentials, commands or raw provider outputs.
    return {"phase": phase, "version": version, "startedAt": started, "updatedAt": updated, "runs": runs}


def observe(database, uid, output, interval=2.0, timeout=1800):
    if interval < 0.1 or timeout <= 0:
        raise ValueError("positive timeout and interval >=0.1 required")
    database = pathlib.Path(database).resolve(strict=True)
    connection = sqlite3.connect(database.as_uri() + "?mode=ro", uri=True, timeout=5)
    connection.execute("PRAGMA query_only=ON")
    deadline = time.monotonic() + timeout
    previous = None
    transitions = []
    with open(os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as evidence:
        os.chmod(output, 0o600)
        try:
            while True:
                state = snapshot(connection, uid)
                if state["phase"] != previous:
                    transitions.append({"phase": state["phase"], "at": state["updatedAt"]})
                    previous = state["phase"]
                    evidence.write(json.dumps({"transition": transitions[-1]}) + "\n")
                    evidence.flush()
                terminal = state["phase"] in TERMINAL
                if terminal or time.monotonic() >= deadline:
                    start = datetime.datetime.fromisoformat(state["startedAt"].replace("Z", "+00:00"))
                    end = datetime.datetime.fromisoformat(state["updatedAt"].replace("Z", "+00:00"))
                    summary = {**state, "terminal": terminal, "durationSeconds": (end - start).total_seconds(),
                               "transitionsObserved": transitions, "observation": "sampled persisted checkpoints; transitions between samples may be missed"}
                    evidence.write(json.dumps({"summary": summary}) + "\n")
                    return summary
                time.sleep(interval)
        finally:
            connection.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--database", required=True)
    parser.add_argument("--execution", required=True)
    parser.add_argument("--output", required=True)
    parser.add_argument("--timeout", type=float, default=1800)
    args = parser.parse_args()
    summary = observe(args.database, args.execution, args.output, timeout=args.timeout)
    print(json.dumps(summary, indent=2))
    return 0 if summary["terminal"] else 2


if __name__ == "__main__":
    raise SystemExit(main())
