#!/usr/bin/env python3
"""Prepare reproducible B01-B05 inputs and observe independently authorized runs.

No subcommand launches a native CLI. Start each stage through the application
or a separately approved standalone harness; record it with observer.py.
"""
import argparse
import hashlib
import json
import os
import pathlib
import subprocess

WORKLOADS = {
    "B01": ("Implement Add(a, b int) int in arithmetic.go with unit tests.",
            ["Add returns the sum for positive, zero and negative integers.", "go test -race ./... passes."]),
    "B02": ("Implement GET /health returning exactly {\"status\":\"ok\"} with status 200 and tests.",
            ["GET /health returns HTTP 200 and the exact JSON object.", "Non-GET requests are rejected.", "go test -race ./... passes."]),
    "B03": ("Implement backend GET /health and wire frontend healthy and unavailable rendering to it.",
            ["Backend GET /health returns 200 and status ok.", "Frontend renders healthy and unavailable states.", "go test -race ./... passes.", "node --test passes in frontend."]),
    "B04": ("Fix integer subtraction used in Add; independent reviewer must inspect edge cases and request revision for any defect.",
            ["Add returns correct sums including negative inputs.", "Regression tests detect the original subtraction bug.", "go test -race ./... passes."]),
    "B05": ("Introduce a versioned health response contract across backend and frontend, preserving v1 behavior and supporting v2 degraded state.",
            ["Existing v1 responses remain compatible.", "Backend and frontend agree on v2 healthy and degraded states.", "Malformed and unknown versions are handled explicitly.", "go test -race ./... passes.", "node --test passes in frontend."]),
}


def prepare(root, workload, developer, reviewer):
    root = pathlib.Path(root)
    root.mkdir(parents=True, exist_ok=False)
    task, criteria = WORKLOADS[workload]
    files = {"backend": {
        "go.mod": "module example.com/efficiency\n\ngo 1.22\n",
        "arithmetic.go": "package efficiency\n\nfunc Add(a, b int) int { return a - b }\n" if workload == "B04" else "package efficiency\n",
        "AGENTS.md": "Implement only the assigned issue. Preserve native permissions. Run go test -race ./.... Do not push or merge.\n",
    }}
    if workload in {"B03", "B05"}:
        files["frontend"] = {
            "package.json": '{"type":"module","engines":{"node":">=22"},"scripts":{"test":"node --test"}}\n',
            "app.mjs": 'export function render() { return "Unknown"; }\n',
            "AGENTS.md": "Implement only the assigned contract. Use node:test. Run node --test. Do not push or merge.\n",
        }
    repositories = []
    for name, entries in files.items():
        repo = root / name
        repo.mkdir()
        for file, content in entries.items():
            (repo / file).write_text(content)
        env = {**os.environ, "GIT_AUTHOR_DATE": "2026-12-02T00:00:00Z", "GIT_COMMITTER_DATE": "2026-12-02T00:00:00Z"}
        for args in (["init", "-q", "--initial-branch=benchmark"], ["add", "."],
                     ["-c", "user.name=Efficiency Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "Deterministic benchmark baseline"]):
            subprocess.run(["git", *args], cwd=repo, env=env, check=True, capture_output=True)
        sha = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=repo, text=True).strip()
        repositories.append({"name": name, "baseline": sha})
    manifest = {"workload": workload, "task": task, "criteria": criteria, "repositories": repositories,
                "developerModel": developer, "reviewerModel": reviewer,
                "configurations": ["standalone", "current", "optimized"],
                "sessionStrategies": ["persistent", "bounded-checkpoint-experimental"],
                "nativeAuthorized": False, "stage": "prepare-only", "automaticRetries": 0}
    canonical = json.dumps(manifest, sort_keys=True).encode()
    manifest["comparisonKey"] = hashlib.sha256(canonical).hexdigest()
    (root / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    (root / "prompt.txt").write_text(task + "\nAcceptance criteria:\n" + "\n".join(criteria) + "\n")
    return manifest


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--workload", choices=WORKLOADS, required=True)
    p.add_argument("--directory", required=True)
    p.add_argument("--developer-model", required=True)
    p.add_argument("--reviewer-model", required=True)
    args = p.parse_args()
    print(json.dumps(prepare(args.directory, args.workload, args.developer_model, args.reviewer_model), indent=2))


if __name__ == "__main__":
    main()
