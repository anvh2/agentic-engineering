# Proposed engineering-knowledge changes (not applied)

> **Historical** (last changed 2026-12-04). Kept as evidence; may not match `master`. Current docs: [map](../../../README.md).

Status: PROPOSAL. The approved engineering-knowledge pack is not edited by this work. Each item needs the usual review before it becomes a document, and each cites the evidence that motivates it.

## P1. Filter-first tool usage for every role

- **Observation.** The runtime now records `tool.call` events with a result size and a `large_result` flag above 16 KiB, next to the model request that made the call. The audit found tool results to be a main driver of prompt growth in resumed sessions.
- **Proposal.** Add a short, role-neutral rule: list or count before reading, read ranges instead of whole files, bound command output (`head`, `rg -l`, `git diff --stat` before `git diff`), and never paste a large result back into a message.
- **How to measure it.** Compare `large_tool_results` per turn and `max_prompt_tokens` before and after, on the same issue.
- **Limit.** The runtime cannot enforce this for native tools. It is guidance, and the measurement above shows whether it works.

## P2. Name the blocker, do not request changes for it

- **Observation.** A reviewer that cannot build or test the change used to send it back for revision. The runtime now classifies a verdict with `BLOCKED` and no `FAILED` criterion as an environment blocker that uses no round.
- **Proposal.** State in the reviewer role that `BLOCKED` is for something the reviewer cannot check, `FAILED` is for a defect found, and `CHANGES_REQUESTED` with only `BLOCKED` criteria stops the attempt for the Director.
- **Limit.** The runtime reads the structured verdict only, so the role text decides how often it applies.

## P3. One definition of tokens and cost in reports

- **Proposal.** Adopt the semantics in the "Token accounting semantics" section of `efficiency-reliability-observability.md` for every report: request, prompt tokens, turn total, cumulative, API-equivalent cost, and runtime context bytes as a separate unit that is never presented as tokens or savings.

## P4. Keep bootstrap size under a stated budget

- **Observation.** The application-injected context measured about 3.6K tokens against about 29.4K for the native baseline in the audit.
- **Proposal.** Record the bootstrap byte budget in the pack manifest so a role or standard that grows past it is visible at review time. This changes no runtime behavior.
