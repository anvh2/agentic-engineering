# M1 runtime hardening

Follow-up to merged PR #79; tracks #78. Baseline: 23df9d05c22ffec1f7ac5920b281cd7d521b4d25. Native Claude-to-Codex collaboration was observed in AEP-01, but full task acceptance was not established. See PR #79 evidence comments and issue #78.

## Remaining scope

- [ ] Enforce explicit current-workspace or isolated-workspace execution and delivery policy, including no-commit constraints.
- [ ] Gate review and Director acceptance on actual acceptance criteria and verification evidence; distinguish blocked, failed, unverified and passed.
- [ ] Preflight native permissions, dependencies and test environment without permission bypass.
- [ ] Audit provider-native usage accounting, cache semantics and duplicate/cumulative events; unavailable values remain unavailable.
- [ ] Persist canonical Team Agent Registry and issue lifecycle/comments/activity in Go + SQLite; preserve immutable run snapshots.
- [ ] Verify all linked repositories, live comments/mentions, per-repository changes and test evidence.
- [ ] Verify stop, bounded retry, restart recovery and duplicate-run fencing.
- [ ] Demonstrate both native provider assignments and explicit Director acceptance on macOS; exact-head CI must pass.

Apply approved engineering-knowledge v1.0.0 rules. Reuse existing runtime and MCP; avoid unrelated UI expansion. This checklist is a proposed implementation sequence, not evidence of completion. Keep #78 open until verified.
