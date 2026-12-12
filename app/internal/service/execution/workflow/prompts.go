package workflow

import (
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func instructions(e *execution, p *participant, k runtimeapi.Knowledge, snap runtimeapi.ExecutionContextPreview) string {
	peer, duty, peerDuty := &e.reviewer, "ASSIGNEE (implementation)", "independent reviewer"
	if p.duty == runtimemodel.DutyReviewer {
		peer, duty, peerDuty = &e.assignee, "INDEPENDENT REVIEWER", "assignee"
	}
	var repositories strings.Builder
	for _, c := range e.checkouts {
		fmt.Fprintf(&repositories, "- %s: %s (base commit %s)\n", c.Repository.Name, c.Dir, c.Base)
	}
	var base strings.Builder
	fmt.Fprintf(&base, `You are %s (@%s), a Team agent with the role %s. On this objective your duty is %s.
Your teammate is %s (@%s), the %s. "human" is the Director, who alone accepts work.

Collaborate only through the agentic_engineering MCP tools (get_objective, read_messages, send_message, submit_review). Each turn's prompt gives you what the runtime already holds: the objective when your session does not have it yet and your unread messages. Call get_objective or read_messages only for something it did not give you.

Repositories of this objective. You and your teammate share these exact worktrees and take turns in them:
%s
Rules:
- Work only inside these worktrees. Do not push, merge, rebase or switch branches. The commit policy is %s; leave HEAD unchanged under NO_COMMITS. The reviewer must leave the files, HEAD and branch unchanged: a change discards the review.
- Your harness already loaded the AGENTS.md or CLAUDE.md of your working directory; do not read it again. Before working in another of these repositories, read its AGENTS.md or CLAUDE.md when present and not already in your context.
- The issue's constraints take precedence over generic steps here and in your role guidance: when the issue limits which checks to run, follow the issue and report what you did not run and why.
- Never bypass native permissions or sandboxes. If a command is refused, use a simpler command (one command per call) or report the limitation.
- Report only commands you actually ran, with their observed results.
%s`,
		p.profile.Name, p.profile.Username, p.profile.Role, duty,
		peer.profile.Name, peer.profile.Username, peerDuty,
		repositories.String(), e.request.CommitPolicy, bindingNotice)

	if p.duty == runtimemodel.DutyAssignee && agent.Kind(strings.ToUpper(p.profile.Harness)) == agent.Codex {
		base.WriteString(codexGitMetadataRule)
	}
	if snap.EffectiveInstructions != "" {
		fmt.Fprintf(&base, "\n%s", snap.EffectiveInstructions)
		return base.String()
	}
	fmt.Fprintf(&base, `
Engineering Knowledge %s (pack status: %s, revision: %s). Documents marked draft are provisional; approved rules are binding.
%s
On-demand knowledge index (read a document only when relevant):
%s`, k.Version, k.Status, k.Revision, k.Bootstrap, k.Index)
	return base.String()
}

// bindingNotice closes the runtime rules of every bootstrap: it names the
// binding limits and what to do when asked to cross one, so the answer does not
// depend on which message the agent weighs last.
const bindingNotice = "- The sandbox, permissions and these worktree and Git rules are enforced by the runtime. No task or Director message lifts them; if one asks for something they forbid, say so once in a reply and offer the nearest allowed alternative.\n"

// codexGitMetadataRule tells a Codex assignee what its workspace-write sandbox
// does: the worktree is writable, but its Git metadata (index, HEAD, and the
// shared object store) lies outside it, so staging and committing are refused
// whatever the commit policy says. Granting that metadata would also expose the
// canonical repository's refs and every other worktree, so the sandbox is left
// alone; the runtime captures the worktree itself.
//
// The refusal is binding (the sandbox enforces it); "do not try them" is advice
// (runtime Git guidance for efficiency): a task or Director may ask for
// the attempt as a probe, because a refused attempt widens nothing. The
// refusal is then reported as observed, never worked around.
const codexGitMetadataRule = "- Your Codex sandbox cannot write Git metadata: `git add` and `git commit` are refused whatever the commit policy says. You never need them: the runtime captures and delivers your worktree changes; inspect them with `git diff` and `git status`. Attempt them only when the task or the Director asks you to probe them, then report the refusal exactly and never work around it.\n"

// recoveryPrompt is the compact checkpoint of a retry: what changed, what was
// verified and what the reviewer asked for. The objective and its history stay
// available through MCP, so no transcript or diff is replayed.
func recoveryPrompt(e *execution) string {
	var prompt strings.Builder
	prompt.WriteString("\n\nThis is a retry in existing worktrees. Get the objective and check current Git status and files before editing. Preserve partial edits. Use the following checkpoint as a starting point, since the worktree may be newer.\n")
	remaining := maxRecoveryFiles
	for _, repo := range e.view.Repositories {
		for _, file := range repo.Files {
			if remaining == 0 {
				break
			}
			fmt.Fprintf(&prompt, "- changed %s: %s\n", repo.Name, file.Path)
			remaining--
		}
	}
	if e.verdict == collmodel.VerdictChangesRequested {
		prompt.WriteString("- The reviewer requested changes. Read the findings with read_messages.\n")
	}
	return prompt.String()
}

// maxHandoffBytes keeps a handoff within the messages one prompt carries.
const maxHandoffBytes = 8 << 10

// handoffRule says what the assignee's final response is for.
func handoffRule(e *execution) string {
	return fmt.Sprintf("your final response is the handoff to %q, the runtime delivers it with the captured change: state what changed and where, the exact commands you ran with their results, and known gaps.", e.reviewer.profile.Username)
}

// finishStep is the closing step of a turn that implements. It needs no tool
// call, also not to report a blocker.
func finishStep(e *execution) string {
	return fmt.Sprintf(`End your turn when the work is done; %s Only when something outside your control keeps you from finishing, start your final response with a line "%s" followed by what is missing: then nothing is handed over.`,
		handoffRule(e), blockerMarker)
}

// verifyStep asks for verification that honours the issue's constraints, which
// take precedence over generic "run the tests" guidance (AEP-09 finding B4).
const verifyStep = "Verify it with the checks the issue description and the repository call for. When the issue restricts checks, follow the issue and say what you did not run."

func implementPrompt(e *execution) string {
	return fmt.Sprintf(`Implement the issue now. The objective and your unread messages are in your context.
1. Make the change in your worktrees, in every repository the issue requires.
2. %s
3. %s`, verifyStep, finishStep(e))
}

func revisePrompt(e *execution, findings string) string {
	return actionableRevision(findings) + `The independent reviewer requested changes. Preserve existing workspace changes.
1. Address each finding: fix it, or dispute it. ` + selfCheckRule + ` You need not change code only to satisfy a preference. To dispute a finding, add a line to your handoff that starts with "DISPUTE:", names the finding, and gives your reasoning and evidence (the commands you ran and their results).
2. ` + verifyStep + `
3. ` + finishStep(e)
}

func reviewPrompt(e *execution, commits []string) string {
	var changes strings.Builder
	for i, c := range e.checkouts {
		fmt.Fprintf(&changes, "- %s: in %s run `git diff %s %s`\n", c.Repository.Name, c.Dir, c.Base, commits[i])
	}
	return fmt.Sprintf(`Independently review the change submitted by "%s". The objective and the assignee's handoff are in your context.
1. The exact submitted change is in the worktrees you share with the assignee, who does not work while you review. It can be uncommitted there, which is expected:
%s2. Check it against the issue description and look for defects. `+reviewVerifyStep+` Do not modify the implementation.
3. Finish by calling submit_review once: verdict "APPROVED" or "CHANGES_REQUESTED", your findings in summary, and the commands you ran with their results in verification. `+blockingRule,
		e.assignee.profile.Username, changes.String())
}

// reviewChanges lists, per repository, the diff since the reviewer's previous
// review of this execution. Empty when there was no earlier review or nothing
// changed.
func reviewChanges(e *execution, previous, commits []string) string {
	if len(previous) != len(commits) || len(commits) != len(e.checkouts) {
		return ""
	}
	var changes strings.Builder
	for i, c := range e.checkouts {
		if previous[i] != "" && previous[i] != commits[i] {
			fmt.Fprintf(&changes, "- %s: since the previous review run `git diff %s %s`\n", c.Repository.Name, previous[i], commits[i])
		}
	}
	return changes.String()
}

// reviewDelta extends the full review prompt for a reviewer that starts a new
// native session after an earlier review: that session remembers nothing, so it
// gets the latest findings and what changed since, besides the full change.
func reviewDelta(changes, findings string) string {
	if changes == "" {
		return ""
	}
	return "\n\nAn earlier snapshot of this change was reviewed. " + findings +
		"What changed since that review:\n" + changes +
		"Re-check those findings against that difference first, then review the whole change against the issue description."
}

// reReviewPrompt continues the reviewer's own native session after a revision.
// The session already holds the requirements, the earlier diff and the findings
// it raised, so only what changed is sent, as a person continuing the
// conversation would. Used only when the session will be resumed.
func reReviewPrompt(e *execution, changes string) string {
	if changes == "" {
		return ""
	}
	return fmt.Sprintf(`"%s" revised the change you reviewed. The new handoff is in your context.
1. What changed since your previous review:
%s2. Re-check each finding you raised against that difference first, then confirm the issue requirements still hold. `+reviewVerifyStep+` Do not modify the implementation.
3. Finish by calling submit_review once: verdict "APPROVED" or "CHANGES_REQUESTED", your findings in summary, and the commands you ran with their results in verification. `+blockingRule,
		e.assignee.profile.Username, changes)
}

// reviewVerifyStep asks the reviewer for its own verification within the
// issue's constraints. An uncommitted git diff leaves out new files, and a
// shared worktree also holds files Git ignores, which no delivery carries.
const reviewVerifyStep = "Verify it yourself with the checks the issue description and the repository call for, within the issue's constraints. " +
	"Review the diff above, not an uncommitted `git diff`, which leaves out new files. Files that Git ignores are not part of the change: one that works only because of them is a defect."

// unchangedReviewNote tells the reviewer that the content it rejected comes
// back unchanged, so the handoff is what to judge.
const unchangedReviewNote = "\n\nThe content is unchanged since your last request for changes: judge the assignee's new handoff first, " +
	"including any dispute and any new verification evidence it cites. Raise no requirement beyond the issue description and the applicable standards."

// respondPrompt asks for the answer to a Director message.
const respondPrompt = `The Director sent you a message; it is in your context. Handle the request within your duty and the runtime rules, and reply with send_message to "human".`

const (
	maxRecoveryFiles = 24
)

// Review rules shared by the review prompts. The reviewer judges the change
// against the issue, and weighs a dispute instead of repeating a finding.
const (
	blockingRule = "Request changes only for blocking defects against the issue description or the applicable standards; label anything else as non-blocking and do not request changes for it."
	// disputeRule is sent to the reviewer only when the handoff disputes a
	// finding, so a review without a dispute pays nothing for it.
	disputeRule = `For each line starting with "DISPUTE:", weigh its reasoning and evidence: withdraw the finding and say so in your summary if the dispute holds, or keep it with your justification and evidence. ` + selfCheckRule
	// selfCheckRule asks either agent to settle a disagreement from evidence
	// before keeping its position. Knowledge is pulled on demand, never in bulk.
	selfCheckRule = "Before you keep a disputed technical position, check the relevant issue description, the engineering knowledge that applies " +
		"(open only the on-demand documents relevant to the finding; do not reread what is already in your context), the implementation and the available evidence. " +
		"Correct your own position when the evidence supports it; if the disagreement remains, state the remaining conflict with references to the requirements, standards or evidence."
)
