# Case study (draft): what an orchestration layer adds to Claude Code and Codex

*Draft for review by the owner. Not published. All figures come from one run per configuration.*

Antra is a desktop application that runs Claude Code and Codex as a team: one agent implements an issue, another reviews it, and the owner accepts the result. We wanted to know what that layer costs and what it returns. So we gave the same tasks to the harnesses directly and to Antra, with the same models, effort and instructions.

## The setup

We used three tasks. Two are real defects from Antra's own history: memory that grew too fast in long chat replies, and agents that were not told about missing tools. The third is a small feature in a Go service and its web client.

Each run started from a repository with a single commit and no history, so no agent could look up the answer. Hidden tests decided whether the work was correct. Token counts came from the harnesses' own records and not from Antra.

## What we found

**The code was equally good.** Fourteen of fourteen finished solutions passed the hidden tests, with and without Antra.

**The reviewer mattered more than the orchestration.** In the small feature, Claude's code could report a degraded service without naming which part had failed. When Claude reviewed Claude, the mistake stayed. When Codex reviewed Claude, it was found in the first round. This happened both inside Antra and outside it.

**For Codex, the developer's turn was not more expensive.** It used 3 to 30 percent fewer tokens through Antra. For Claude it used 1.1 to 2.9 times as many. Two identical native Claude runs also differed by a factor of 1.9, so small differences mean little.

**The complete workflow cost more.** With review, the small feature used between 1.3 and 3 times the tokens. Most of that came from two defects in how Antra asks for and accepts evidence.

**The owner had less to pass on.** Antra needed three actions, whatever the number of review rounds. Without it, someone has to start each session and carry the review back to the developer.

## What went wrong

Antra completed four of seven comparison runs. One run was stopped by a token limit that we had set too low. Two ended wrongly although the code was finished and correct:

- Claude continued after background work and reported its result more than once. Antra took the second report for an error.
- A review ended by itself and was shown as stopped by the owner. We have a likely cause but no proof yet.

Our conclusion is that this revision is not ready to run unattended. We recommend that these defects are fixed before anything else.

## What we take from it

1. **Let a different harness review.** In our sample this was the only choice that changed the result.
2. **Test with long tasks.** The confirmed defect appeared only in a task whose tests ran for more than ten minutes.
3. **Measure from outside.** Because we did not rely on Antra's own count, we noticed that it had missed 631,021 tokens in one turn.

## What we do not claim

One run per configuration cannot show typical behaviour. The tasks come from one project, and the fourth comparison, a long documentation task, was not completed. The tasks should be repeated several times after the defects are fixed.
