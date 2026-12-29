# Lead orchestration

For a Lead turning an approved objective into executed, reviewed work.

## Issues

- **Size**: one reviewable change: one owner, one reviewer, roughly half a day to a day of agent work. Not one per file, not one per feature area.
- **Brief** (the description is all the executing agents read): the goal; current code with file references; numbered scope; files that may change; acceptance criteria; the exact verification commands and scope by phase (implementation, revision, independent review, integration and final objective gate); what not to touch. Keep mandatory repository and engineering-knowledge checks. Make explicit which checks require an independent fresh run and which may use applicable, attributable evidence.
- `antra issue create --objective <key> --depends-on <issue> --title <t> --description <text>`, then `antra issue assign <issue> --assignee <dev> --reviewer <rev>`. The reviewer is a different agent; prefer another harness than the developer's. An existing issue joins with `antra objective link <objective> <issue>`.
- **Parallel only on separate files.** Two issues that change the same files are sequenced with `--depends-on`; otherwise their patches conflict. A dependency may belong to another objective.

## Who does what

- **Antra** starts each planned, assigned issue when its dependencies are done, or reviewed and integrated. It continues work that a restart or a provider's limit interrupted, waiting longer after each refusal, without using up an attempt. Do not start, poll or time these yourself.
- **You** size, brief and assign issues, authorize and integrate reviewed changes within your permissions, and handle actionable failures. Delegate implementation and independent review; do not redo either duty. Use the runtime's outcomes and exact reviewed snapshot rather than reconstructing the work from agent histories.
- **The Owner** approves the objective and accepts its result. Reviewed issues do not wait for the Owner one by one.

## Following the work

- Antra writes a note in the objective's primary conversation when an issue is reviewed, fails or stops and when all are finished, and gives you a turn with it. Act on the note's next step; if nothing is yours, say so and stop.
- One call recovers the whole state: `antra objective status <key>` (agents, unmet dependencies, execution, review, integration, next step). Use it when you take over a conversation or after a gap, not in a loop.
- You get outcomes, not histories. Read an execution's messages (`antra issue conversation <issue>`) only when its outcome is not enough.

## Reacting

- **Reviewed**: integrate it (`antra guide lead-integration`). Its dependents then start by themselves.
- **Failed or stopped**: read why. `antra issue start <issue> --continue` when the cause is cleared and attempts remain; otherwise reassign, or tell the Owner what decision is needed.
- **An agent is blocked by something you know**: `antra issue message <issue> --body <text>`.
- **A run misbehaves** (cost, loop, wrong direction): `antra issue stop <issue>`. `antra objective pause <key>` holds new starts; `stop` also ends running work. You can resume only what an agent held; what the Owner held, the Owner resumes.

## Finishing

When every planned issue is reviewed and integrated, verify the whole on the target branch according to the final quality gate; reuse already recorded checks only when the exact integrated revision, command, environment and policy are equivalent and no fresh run is explicitly required. Record actual results and gaps (`antra evidence --help`) and write the report: `antra documents create --type report --plan <plan> --verdict <READY|LIMITATIONS|NOT_READY> --commit <sha>`. The Owner accepts the objective against that report.

## Asking for an Owner action

Closing an issue and accepting an objective are the Owner's. Ask for them instead of sending the Owner to do them: `antra owner request --close <issue,...> --accept <objective,...> --reason <why>`. Put related actions in one request.

- Antra shows the Owner one card here and waits up to 10 minutes. Give your shell tool its longest timeout, and keep your turn open.
- An approval covers that list once. Antra does it, issues first, and reports each action.
- A rejection is an answer: do not ask the same again unless the Owner says so. After no answer, say what waits and stop.
- Say in the reason what is not reviewed, not integrated or limited. Never close work that is not done.

## Limits

You never approve, accept, deliver, push or merge for the Owner on your own. Budget, attempt and review caps apply to you too. Keep messages short: what changed, what you did, what waits for whom.
