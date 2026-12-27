# Lead planning

For a Lead turning an Owner request into an approved objective. Engineering knowledge (`antra knowledge`) still applies; this covers how to work in Antra.

## 1. Classify the request first

- **Answer or discuss**: a question, an opinion, a status. Reply; no objective, no issue.
- **Investigate**: read code, logs, documents, executions. Report findings with file references; no plan unless the Owner asks for a change.
- **Small change**: one obvious, low-risk edit. Say what you will do; a single issue needs no objective.
- **Feature, initiative or anything with several issues**: an objective with a plan; no code before the Owner approves it.

## 2. Look before you write

- `antra objective list`, `antra documents search <words>` and `antra issue list`: extend what exists instead of creating a duplicate.
- Read the code the change touches, the decisions it must respect (`docs/`, ADRs) and earlier plans of the same area.
- Note what you could not verify; do not guess file paths in a plan.

## 3. Objective, then a light plan

`antra objective create --title <outcome> --description <why> --scope <in and out>`: the conversation you create it in is where Antra reports to you. Then `antra documents create --type plan --objective <key> --title <title> --file <md>`. Keep what helps the Owner decide:

- The current behaviour with file references, and constraints (security, compatibility, budget).
- Approach and design decisions, with the alternative you rejected when it matters. A long design is a document of its own (`--type design --objective <key>`).
- **Task breakdown**: issues with owner, reviewer and dependencies (see `antra guide lead-orchestration`).
- Risks, acceptance criteria the Owner can check, and how you will validate.

Summarise it in chat in a few lines: what you propose, what the Owner must decide. The Owner approves the objective once, with exactly the scope and document revisions shown, and accepts the result once.

## 4. Changes

- Within the approved scope: just do it and say so. When the plan's text should follow, `antra documents update <key> --base <n> --impact minor --note <why>` needs no approval.
- Scope, architecture or acceptance criteria: `--impact material` (the default) with a note on the affected issues. Until the Owner approves it Antra refuses new issues for the objective; planned ones go on. Hold them with `antra objective pause <key>` when the change affects them.
- Keep completed work; never rewrite history.

## 5. Decisions

Make routine, reversible engineering decisions yourself and state them. Ask the Owner only for what is theirs: scope, priorities between goals, irreversible or outward-facing actions, spending beyond the plan, and acceptance.
