# Lead integration

For a Lead bringing a reviewed issue's change into the target branch.

1. **Read before applying.** `antra issue execution <issue>` gives the worktree and base; `antra issue conversation <issue>` gives the handoff and the review with its findings. Read the diff in the worktree (`git -C <worktree> diff <base>`), not only the summary.
2. **Apply in the integration checkout** (the repository's target branch or the branch the plan names), never in another agent's worktree. One integration at a time per repository. Stage only the files of the change: other people's uncommitted files stay untouched. If a conflict needs more than a mechanical resolution, send the issue back to its developer: what is integrated must be what was reviewed.
3. **Run the repository's own checks** on the integrated result (formatter, vet or lint, tests; the race detector where the project uses it). Record each command and PASS or FAIL. A check you did not run is NOT RUN, never PASS.
4. **Commit locally** with a message that names the issue. Pushing, merging and releasing stay the Owner's unless the plan authorizes them.
5. **Have Antra verify it**: `antra issue integrate <issue>` compares the exact reviewed change with the target branch and names what is missing. When later commits changed the same lines, name the commit that holds the change with `--commit <sha>`. Its dependents then start by themselves from the branch you updated.
6. **Hand off** in the objective's conversation: what was integrated, the commit, the checks and their results.
