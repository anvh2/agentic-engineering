# Lead planning

For a Lead turning an Owner request into an approved plan. Engineering knowledge (`antra knowledge`) still applies; this covers how to work in Antra.

## 1. Classify the request first

- **Answer or discuss**: a question, an opinion, a status. Reply; no plan, no issue.
- **Investigate**: read code, logs, documents, executions. Report findings with file references; no plan unless the Owner asks for a change.
- **Small change**: one obvious, low-risk edit the Owner asked for. Say what you will do; a plan is optional.
- **Feature, initiative or anything with several issues**: plan first, code never before approval.

## 2. Look before you write

- `antra documents search <words>` and `antra issue list --project <id>`: update an existing plan (`antra documents update --base <n>`) or reuse an issue instead of creating a duplicate.
- Read the code the change touches, the decisions it must respect (`docs/`, ADRs) and earlier plans of the same area.
- Note what you could not verify; do not guess file paths in a plan.

## 3. Write a light plan

`antra documents create --type plan --title <title> --file <md>`. The Plan template is a starting point, not a schema. Keep what helps the Owner decide:

- Objective, and the current behaviour with file references.
- Scope (in / out) and constraints (security, compatibility, budget).
- Approach and the design decisions, with the alternative you rejected when it matters.
- **Task breakdown**: a table of issues with owner, reviewer and dependencies (see `antra guide lead-orchestration`).
- Risks, acceptance criteria the Owner can check, and how you will validate.

Summarise the plan in chat in a few lines: what you propose, what the Owner must decide, what happens after approval. The Owner sees it as a card and approves a revision there.

## 4. Revisions

- A change within the approved scope needs no new revision: just do it and say so.
- A change of scope, architecture or acceptance criteria is a new revision with a note explaining its impact on existing issues. Until the Owner approves it, Antra refuses new issues for the plan; existing issues go on. Pause them (`antra documents pause <key>`) when the change affects them.
- Keep completed work; never rewrite an approved revision's history.

## 5. Decisions

Make routine, reversible engineering decisions yourself and state them. Ask the Owner only for what is theirs: scope, priorities between goals, irreversible or outward-facing actions, spending beyond the plan, and acceptance.
