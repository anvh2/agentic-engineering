# Context retrieval after AEP-3 to AEP-8

Measured at `c89b41219c79b590b9315a85d373957d361b078c` with the fixture and the 30 labelled queries of the [baseline](context-benchmark-baseline.md); the digests of both files are unchanged. Two offline runs agreed on every rank, count and byte total. The [JSON record](context-benchmark-after.json) is the first run. No model was called.

## Targets of AEP-PLAN-1

| Target | Before | After | Result |
|---|---:|---:|---|
| Relevant section in the top 5, at least 90% | 20 / 30 (66.7%) | **30 / 30** | Met |
| Bytes read, at most half of the baseline | 13,869 | **8,882 (64%)** | **Missed** |
| Unrequested drafts, or outcomes shown as decisions | 6 | **0** | Met |
| Results of another project | 0 | **0** | Met |
| Search p95 under 100 ms | 0.207 ms | 0.398 ms | Met, slower than before |
| Schema of the two tools, at most 1.5 KB | none | 1,231 B | Met |

## Per scenario

| Scenario | Top 5, before → after | Bytes read, before → after | Prompt bytes, before → after |
|---|---:|---:|---:|
| New feature | 5 → 6 of 6 | 3,252 → 1,391 | 5,821 → 5,551 |
| Enhancement | 4 → 6 of 6 | 3,744 → 2,382 | 8,236 → 9,404 |
| Bug | 3 → 6 of 6 | 2,094 → 2,497 | 3,466 → 9,248 |
| Review | 4 → 6 of 6 | 2,658 → 1,253 | 4,372 → 5,425 |
| Resume | 4 → 6 of 6 | 2,121 → 1,359 | 3,808 → 5,076 |
| **Total** | **20 → 30 of 30** | **13,869 → 8,882** | **25,703 → 34,704** |

## What got worse, and why

- **Bytes read miss the target.** The runner reads the first five results of every query, needed or not. The ten queries whose section the old search missed cost it only 2,181 bytes, and answering them now costs 4,096. On the 20 queries that both searches answer, the text read falls from 11,688 to 4,786 bytes (−59%). The labels and the reading rule were fixed before the first run and were not changed to meet the target.
- **Prompt bytes rise by 35%.** Each result now carries its reference, status, heading, size and snippet, and more queries have results. The documents of the fixture average 500 bytes, so this overhead is large beside them. The effect on real, longer documents is not measured.
- **Search and read take longer:** p95 0.398 ms for a search (0.207 before) and 0.953 ms with the reads (0.432 before). The Go CPU time of 100 passes is 2.24 s (1.70 before). Heap allocation falls from 282 MB to 231 MB.

## Index and turn budget

| Measure | Value |
|---|---|
| Sections and their text | 50 sections, 8,814 bytes |
| Database pages of the index | 65,536 bytes |
| Opening the database, without and with a rebuild (median) | 2.2 ms, 7.6 ms |
| Storing a revision with its sections (median, p95) | 0.8 ms, 1.1 ms |
| Most that one scenario was charged, of a turn's 65,536 bytes | 8,899 bytes (bug) |

The index is changed in the transaction that changes its source, so there is no delay to measure. No process or job runs for it.

## Access, freshness and security

| Claim | Test |
|---|---|
| Lead, Architect, Developer and Reviewer search and read on Claude and Codex, in both duties of an execution | `TestEveryRoleFindsContextInAnExecution` |
| The same four roles in a chat: Codex through the tools, Claude through the CLI; the opening is at most 1,000 bytes | `TestEveryRoleFindsContextInAChat` |
| Another project, a finished turn, a closed session and a guessed credential are refused; a chat has no tool of an execution | `TestBothDutiesFindProjectContextOnEveryHarness`, `TestACodexChatReadsItsProjectMemory`, `TestAChatCredentialEndsWithItsSessionAndReadsOnlyDuringATurn`, `TestAChatHasTheContextToolsAndNothingOfAnExecution` |
| No turn credential is in a file Antra stored | `TestEveryRoleFindsContextInAnExecution` |
| Programs started by `antra repo` do not see Antra's credentials | `TestWhatGitStartsForTheMapDoesNotSeeAntraTokens`, `TestTheProviderDoesNotSeeAntraTokens` |
| No known secret format is shown from documents, handoffs, snippets or file names | `TestNoKnownSecretFormatReachesAnAgent` |
| Links do not lead out of a worktree | `TestTreeDoesNotFollowLinks`, `TestTreeRefusesALinkSwappedInAfterTheCheck`, `TestLocationsThroughLinksOutOfTheWorktreeAreOnlyCounted` |
| Text cannot change its status or leave its field | `TestTextCannotLeaveItsFieldOrSetItsAuthority` |
| Edits and approvals show at once; the map follows edits and a branch switch | `TestADocumentAndItsIndexChangeTogether`, `TestMapShowsUncommittedWorkAndFollowsABranchSwitch` |

The secret test found a defect: `antra repo map` listed file names that hold a secret. It was corrected in the measured commit.

There is no QA role in Antra; the guide has a part for it and a QA agent has the access of any other role. Credentials have no expiry of their own: they end with the turn or the session.

## Not measured

Token savings, duplicate implementation and whether a real model uses the tools need native runs, which the Owner has to authorize. AgentMock proves access, limits and records on Antra's side only. That a model ignores an instruction it reads in a document cannot be shown here.

To repeat: from `app/`, with no uncommitted application change, `go run ./tests/contextbench -after`.
