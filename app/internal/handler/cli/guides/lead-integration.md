# Lead integration

For a Lead bringing a reviewed issue's change into the base branch.

1. **Read before applying.** `antra issue execution <issue>` gives the worktree and base; `antra issue conversation <issue>` gives the handoff and the review with its findings. Read the diff in the worktree (`git -C <worktree> diff <base>`), not only the summary.
2. **Apply in the integration checkout** (the repository's base branch or the branch the plan names), never in another agent's worktree. Stage only the files of the change: other people's uncommitted files in the checkout stay untouched. Resolve conflicts yourself and re-read the result.
3. **Run the repository's own checks** on the integrated result (formatter, vet or lint, tests; the race detector where the project uses it). Record each command and PASS or FAIL. A check you did not run is NOT RUN, never PASS.
4. **Commit locally** with a message that names the issue. Pushing, merging and releasing stay the Owner's unless the plan authorizes them.
5. **Then unblock**: start dependents with `antra issue start <issue> --after-review`; their worktrees start from the base you just updated.
6. **Hand off** in the plan's conversation: what was integrated, the commit, the checks and their results, what waits for the Owner (acceptance of each reviewed issue).
