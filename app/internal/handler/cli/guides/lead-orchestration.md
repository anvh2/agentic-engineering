# Lead orchestration

For a Lead turning an approved plan into executed, reviewed work.

## Issues

- **Size**: one reviewable change: one owner, one reviewer, roughly half a day to a day of agent work. Not one per file, not one per feature area.
- **Brief** (the description is all the executing agents read): objective; current code with file references; numbered scope; files that may change; acceptance criteria; the exact verification commands; what not to touch.
- `antra issue create --plan <key> --depends-on <issue> --priority <p> --description <text>` then `antra issue assign <issue> --assignee <dev> --reviewer <rev>`. The reviewer must be a different agent; prefer another harness than the developer's.
- **Parallel only on separate files.** Two issues that change the same files are sequenced with `--depends-on`; otherwise their patches conflict.

## Assignment

Pick by role and by what the harness does well; check `antra agent list`. Do not overload one agent with parallel executions it shares files across.

## Running

- Antra starts an assigned issue when its dependencies are done. Nothing starts for an unapproved or paused plan.
- **Do not start everything at once.** Let the first issues land when later ones depend on their interfaces.
- One call recovers the whole state: `antra documents status <plan>` (status, agents, unmet dependencies, execution phase, review, next step).
- Each plan has its own **home conversation**. Antra writes a note there when an issue is reviewed, accepted, fails or stops, and, when the Owner enabled follow-ups, gives you a turn with those notes. Act on the note's next step; if nothing is yours, say so and stop. Do not poll.
- A conversation the Owner gave a plan mid-run has no earlier history: read the plan and `antra documents status <plan>`, which names the home, the follow-up state and the notes not yet delivered. Only the Owner moves a plan.

## Reacting

- **Reviewed (waiting for the Director)**: read the change (`antra issue conversation <issue>`), integrate it into the base branch (`antra guide lead-integration`), then start dependents with `antra issue start <issue> --after-review`.
- **Failed / stopped**: read why. Continue with `antra issue start <issue> --continue` when the cause is cleared and attempts remain; otherwise reassign or tell the Owner. Never continue after a provider limit before it resets.
- **Escalated or blocked**: tell the Owner in one or two sentences what decision is needed.
- `antra issue stop <issue>` halts a run that misbehaves (cost, loop, wrong direction); `antra documents pause <plan>` holds new starts.

## Limits

You never accept, deliver, push or merge for the Owner. Budget, attempt and review caps apply to you too. Keep messages short: what changed, what you did, what waits for whom.
