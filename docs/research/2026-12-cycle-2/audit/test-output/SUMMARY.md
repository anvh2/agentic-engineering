# Test run summary (master 51554ae5, Linux, 2026-12-15)

Host: Linux amd64, 4 CPUs, Go 1.27.5 (GOTOOLCHAIN=local; go.mod requires 1.26.12), Node from the existing install. Runs overlapped, so durations include contention. Raw durations: `_durations.txt`.

| Command | Result | Duration | File |
|---|---|---|---|
| npm run typecheck | pass | 7 s | npm-typecheck.txt |
| npm run build (byte-identical copy of app/frontend so dist/ in the checkout stays untouched) | pass, 712 kB chunk warning | 10 s | npm-build.txt |
| npm test | 23/23 pass | 3 s | npm-test.txt |
| gofmt -l . | clean | 1 s | gofmt_-l.txt |
| go vet ./... | clean | 109 s | go_vet.txt |
| go vet -tags integration ./tests/collaboration | clean | 15 s | go_vet_-tags_integration_tests_collaboration.txt |
| go vet -tags nativeacceptance ./tests/... | clean | 17 s | go_vet_-tags_nativeacceptance_tests.txt |
| go build ./... | pass | 7 s | go_build.txt |
| go test -race -count=1 -timeout 45m -json ./... | packages: 40 pass, 2 fail, 31 no tests; top-level tests: 688 pass, 20 fail, 4 skip. Failures only in internal/external/acpclient (8) and internal/external/agent (12): "list processes: unsupported operation" (macOS-only) | 2229 s | go-test-race.txt |
| go test -race -count=1 -timeout 60m -tags integration -json ./tests/... | packages: 13 pass, 9 no tests; top-level tests: 253 pass, 0 fail, 3 skip (real-EK tests need AE_KNOWLEDGE_ROOT) | 1977 s | go-test-race-integration-tests.txt |
| go test -count=1 -coverpkg=./... -coverprofile ./... | same 2 packages fail; hand-written production coverage 75.4% (all 61.2%) | 207 s | go-test-cover.txt, coverage.out, coverage-by-module.txt |
| golangci-lint v2.15.0 run --timeout=5m ./... | 0 issues | 120 s | golangci-lint.txt |
| govulncheck v1.1.4 ./... | NOT RUN: vuln.go.dev blocked by this network (403) | 16 s | govulncheck.txt |
| gitleaks v8.30.1 dir --redact=100 --no-banner . | no leaks (4.39 MB) | 26 s | gitleaks-dir.txt |
| Targeted: real-EK knowledge tests (AE_KNOWLEDGE_ROOT=/home/user/w/ek at 4a278a7), in the copy | 3/3 pass | 11 s | go-test-knowledge-real-ek.txt |
| Targeted: -race -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb | 2/2 packages ok | 19 s | go-test-duckdb-integration.txt |
| Targeted: -race -tags duckdbintegration -run DuckDB ./tests/execution | 9 pass, 0 fail | 89 s | go-test-duckdb-execution.txt |
| Experiment: v37 database upgraded to head | 18 non-empty tables, then 0; backup and report written | <1 s | exp-upgrade-v37-to-head.txt |
| Experiment: upgrade time vs Director chat messages | 2.5k: 3.7 s; 5k: 12.5 s; 10k: 52 s; 20k: 4 min 10 s; 100k: not finished in 10 min | about 15 min | exp-upgrade-v37-scaling.txt, exp-upgrade-v37-to-head.txt |
| Experiment: gh lookup uses the parent PATH | not found unless on the parent PATH | <1 s | exp-gh-path.txt |
| Experiment: runtime lease kept by an orphaned grandchild | restart refused for 6 s, until it exits | 6 s | exp-lease-orphan.txt |
| Experiment: F-001 pack import, then launch | import ok (44 entries); Go developer and reviewer launch fail with a checksum mismatch | <1 s | exp-f001-pack-import.txt |

Not run (cannot on this host): macOS CI jobs, the Wails build and DMG, native Claude or Codex turns, tests/ui (needs a live window), tests/stress (not requested), mutation testing. Experiment code: /home/user/w/tools-audit/ (a copy of app/ plus zz_audit_*_test.go files); nothing was added to /home/user/w/ae, and `git status` there is clean.
