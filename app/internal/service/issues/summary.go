package issues

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// How a repeated rejection of unchanged content is escalated.
const (
	// EscalationDisputed: the assignee disputed the findings and the reviewer
	// kept them after weighing the dispute.
	EscalationDisputed = "DISPUTED"
	// EscalationStalled: the assignee neither changed the content nor disputed
	// the findings, and the reviewer's unresolved criteria did not move.
	EscalationStalled = "STALLED"
)

// Bounds of the agent text the runtime quotes back to the Director.
const (
	maxQuotedFindings = 1200
	maxQuotedEvidence = 200
	maxQuotedLine     = 400
	maxQuotedLines    = 5
	maxSummaryFiles   = 10
	maxSummaryText    = 6000
	// disputeMarker starts a line of the assignee's handoff that contests a
	// finding. The revise prompt asks for it; it is the only signal of a dispute
	// the runtime reads.
	disputeMarker = "DISPUTE:"
)

// rejection is the runtime's judgement of the reviewer's latest request for
// changes in the current attempt: which content it rejected and which criteria
// it left unresolved. A second rejection of the same content is escalated when
// it shows no progress. It is persisted with the checkpoint; the review and
// message text stay in the store and are read from there.
type rejection struct {
	Trees      []string `json:"trees"`      // the content rejected, per repository
	Unresolved []string `json:"unresolved"` // criteria the review did not pass
	Message    int64    `json:"message"`    // last collaboration message once recorded
	Runs       int      `json:"runs"`       // runs recorded once the review finished

	// Set only when the rejection was escalated.
	Escalated string `json:"escalated,omitempty"` // EscalationDisputed or EscalationStalled
	Since     int64  `json:"since,omitempty"`     // the assignee's answer follows this message
	Evidence  int    `json:"evidence,omitempty"`  // passing test commands the assignee ran since the previous rejection
}

// summaryInputs is what the execution summary reads from the store: the review
// and message text are not kept in memory.
type summaryInputs struct {
	usage    string
	findings string   // the latest review requesting changes, bounded
	handoff  string   // the assignee's answer to an escalated rejection, bounded
	dispute  []string // its DISPUTE lines
}

// repeatedRejection decides what a second rejection of unchanged content
// means. It reads only structured verification:
//
//   - a criterion unresolved now that was not before is a new finding the
//     assignee can act on, so the loop continues;
//   - fewer unresolved criteria is progress (for example evidence the assignee
//     added without changing code), so the loop continues;
//   - otherwise nothing moved: a dispute the reviewer kept is DISPUTED, and a
//     resubmission without a dispute is STALLED. Both are escalated.
func repeatedRejection(previous, current []string, disputed bool) string {
	for _, id := range current {
		if !slices.Contains(previous, id) {
			return ""
		}
	}
	if len(current) < len(previous) {
		return ""
	}
	if disputed {
		return EscalationDisputed
	}
	return EscalationStalled
}

// unresolvedCriteria lists, once each and sorted, the criteria a review did not
// pass.
func unresolvedCriteria(results []CriterionResult) []string {
	ids := []string{}
	for _, r := range results {
		if !satisfied(r.Status) && !slices.Contains(ids, r.ID) {
			ids = append(ids, r.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

// disputeLines returns the lines of a handoff that contest a finding.
func disputeLines(body string) []string {
	var lines []string
	for line := range strings.Lines(body) {
		text := strings.TrimLeft(strings.TrimSpace(line), "-*> ")
		if len(text) >= len(disputeMarker) && strings.EqualFold(text[:len(disputeMarker)], disputeMarker) {
			lines = append(lines, quote(text, maxQuotedLine))
		}
	}
	return lines
}

// assigneeEvidence counts the passing test commands the assignee's turns ran
// after the given number of runs.
func assigneeEvidence(view Execution, since int) int {
	turns := map[string]bool{}
	for _, run := range view.Runs[min(since, len(view.Runs)):] {
		if run.Duty == core.DutyAssignee {
			turns[run.TurnID] = true
		}
	}
	n := 0
	for _, c := range view.Commands {
		if turns[c.TurnID] && c.Test && c.Succeeded {
			n++
		}
	}
	return n
}

// quote bounds agent text quoted in a runtime record.
func quote(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

// escalationText is the Execution Log entry of an escalated rejection.
func escalationText(r rejection) string {
	criteria := "no criterion"
	if len(r.Unresolved) > 0 {
		criteria = strings.Join(r.Unresolved, ", ")
	}
	if r.Escalated == EscalationDisputed {
		return fmt.Sprintf("Escalated to the Director: the assignee disputed the findings on %s and the reviewer kept them on the unchanged change. No further round was started", criteria)
	}
	return fmt.Sprintf("Escalated to the Director: the reviewer rejected the unchanged change again on %s, and the assignee neither revised it nor disputed the findings. No further round was started", criteria)
}

// summarizeLocked records the execution summary for the current outcome once.
// The key ignores the number of runs, so answering the Director without
// changing the approved result does not repeat it; a retry is a new attempt
// and a new outcome. The key is persisted, so recovery does not repeat it.
func (s *Service) summarizeLocked(e *execution, in summaryInputs) {
	key := fmt.Sprintf("%d|%s|%s|%s", e.view.Attempt, e.view.Phase, e.view.Error, e.view.ApprovedReview)
	if e.summarized == key {
		return
	}
	e.summarized = key
	s.recordLocked(e, "summary", "Runtime", executionSummary(e.view, e.rejection, s.maxRounds, in))
}

// readSummaryInputs reads what the summary needs from the store, outside the
// Service lock, the way a view is hydrated: provider usage of the execution's
// runs, the latest blocking review and, for an escalation, the assignee's
// answer. A read that fails leaves its part marked unavailable.
func (s *Service) readSummaryInputs(ctx context.Context, e *execution) summaryInputs {
	s.mu.Lock()
	view := Execution{Attempt: e.view.Attempt, Runs: slices.Clone(e.view.Runs)}
	objectives := append(slices.Clone(e.history), e.view.ObjectiveID)
	assignee := e.assignee.profile.Username
	var escalated *rejection
	if e.rejection != nil && e.rejection.Escalated != "" {
		escalated = e.rejection
	}
	s.mu.Unlock()
	in := summaryInputs{usage: usageSummary(currentRuns(view))}
	objectiveID := objectives[len(objectives)-1]
	if objectiveID == "" {
		return in
	}
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
	defer cancel()
	in.usage = s.recordedUsage(readCtx, view, objectives)
	if reviews, err := s.store.ListReviews(readCtx, objectiveID); err != nil {
		in.findings = "unavailable, the reviews could not be read"
	} else if review := blockingReview(reviews); review != nil {
		in.findings = quote(review.Summary, maxQuotedFindings)
	}
	if escalated != nil {
		var err error
		if in.handoff, in.dispute, err = s.assigneeHandoff(readCtx, objectiveID, assignee, escalated.Since); err != nil {
			in.handoff = "unavailable, the messages could not be read"
		}
	}
	return in
}

// recordedUsage totals the provider usage the turn store holds for the runs.
func (s *Service) recordedUsage(ctx context.Context, view Execution, objectives []string) string {
	known := make(map[string]bool, len(view.Runs))
	for _, run := range view.Runs {
		known[run.TurnID] = true
	}
	var turns []core.TurnSummary
	for _, objectiveID := range objectives {
		recorded, err := s.store.ListTurns(ctx, objectiveID, core.MaxReadLimit)
		if err != nil {
			return "Usage: unavailable, the recorded usage could not be read."
		}
		for _, turn := range recorded {
			if known[turn.TurnID] {
				turns = append(turns, turn)
			}
		}
	}
	applyTurns(&view, turns)
	return usageSummary(currentRuns(view))
}

// executionSummary explains an outcome from persisted execution data only: no
// model writes it. The Activity view shows it on one line, so its parts are
// sentences.
func executionSummary(view Execution, last *rejection, maxRounds int, in summaryInputs) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Execution summary, attempt %d. ", view.Attempt)
	switch view.Phase {
	case PhaseInReview:
		b.WriteString("Outcome: IN_REVIEW, the implementation was independently approved. ")
	case PhaseStopped:
		b.WriteString(stoppedOutcome(view.Cause))
	default:
		fmt.Fprintf(&b, "Outcome: %s: %s. ", view.Phase, cmp.Or(view.Error, "no reason was recorded"))
	}
	fmt.Fprintf(&b, "Review rounds: %d of %d. ", view.ReviewRounds, maxRounds)
	b.WriteString(completedWork(view))
	b.WriteString(criteriaSummary(view.Verification))
	if view.Phase != PhaseInReview && in.findings != "" {
		fmt.Fprintf(&b, "Unresolved findings (latest review requesting changes): %s ", sentence(in.findings))
	}
	if last != nil {
		b.WriteString(positions(*last, in))
	}
	b.WriteString(blockers(view.Verification))
	fmt.Fprintf(&b, "Director: %s. ", nextAction(view))
	b.WriteString(in.usage)
	return quote(b.String(), maxSummaryText)
}

// stoppedOutcome describes a STOPPED run by its recorded cause. Only an
// owner stop is attributed to the Director.
func stoppedOutcome(cause Cause) string {
	switch cause {
	case CauseOwnerStop:
		return "Outcome: STOPPED by the Director before completion. "
	case CauseShutdown:
		return "Outcome: STOPPED because the application shut down before completion. "
	}
	return "Outcome: STOPPED before completion; no owner stop was recorded. "
}

func completedWork(view Execution) string {
	var b strings.Builder
	var purposes []string
	counts := map[string]int{}
	runs := currentRuns(view)
	for _, run := range runs {
		if counts[run.Purpose] == 0 {
			purposes = append(purposes, run.Purpose)
		}
		counts[run.Purpose]++
	}
	parts := make([]string, 0, len(purposes))
	for _, p := range purposes {
		parts = append(parts, fmt.Sprintf("%s %d", p, counts[p]))
	}
	fmt.Fprintf(&b, "Completed: %d turns", len(runs))
	if len(parts) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(parts, ", "))
	}
	for _, r := range view.Repositories {
		if len(r.Files) == 0 {
			continue
		}
		files := make([]string, 0, maxSummaryFiles)
		for _, f := range r.Files[:min(len(r.Files), maxSummaryFiles)] {
			files = append(files, f.Path)
		}
		more := ""
		if len(r.Files) > len(files) {
			more = fmt.Sprintf(" and %d more", len(r.Files)-len(files))
		}
		fmt.Fprintf(&b, "; %s changed %d files: %s%s", r.Name, len(r.Files), strings.Join(files, ", "), more)
	}
	if view.ApprovedReview != "" {
		fmt.Fprintf(&b, "; approved review %s", view.ApprovedReview)
	}
	b.WriteString(". ")
	if earlier := len(view.Runs) - len(runs); earlier > 0 {
		label := "Earlier attempts"
		for _, run := range view.Runs {
			if run.Attempt == 0 {
				label = "Earlier or unattributed attempts"
				break
			}
		}
		fmt.Fprintf(&b, "%s: %d turns, kept as history and not counted here. ", label, earlier)
	}
	return b.String()
}

func criteriaSummary(results []CriterionResult) string {
	if len(results) == 0 {
		return "Acceptance criteria: no review verdict was recorded. "
	}
	var passed, unresolved, owner []string
	for _, r := range results {
		switch {
		case satisfied(r.Status):
			if !slices.Contains(passed, r.ID) {
				passed = append(passed, r.ID)
			}
		case r.Status == "BLOCKED" && r.Blocker == BlockerOwner:
			owner = append(owner, r.ID)
		default:
			unresolved = append(unresolved, fmt.Sprintf("%s %s (%s)", r.ID, r.Status, quote(r.Evidence, maxQuotedEvidence)))
		}
	}
	var b strings.Builder
	b.WriteString("Acceptance criteria: passed ")
	b.WriteString(list(passed))
	b.WriteString("; unresolved ")
	b.WriteString(list(unresolved))
	if len(owner) > 0 {
		b.WriteString("; left to the Director's own verification ")
		b.WriteString(list(owner))
	}
	b.WriteString(". ")
	return b.String()
}

func positions(r rejection, in summaryInputs) string {
	switch r.Escalated {
	case EscalationDisputed:
		return fmt.Sprintf("Disagreement. Assignee: %s Reviewer, keeping its findings after weighing the dispute: %s ",
			sentence(strings.Join(in.dispute, " | ")), sentence(cmp.Or(in.findings, "no findings text was recorded"))) + evidenceNote(r)
	case EscalationStalled:
		return "No progress: the content is unchanged since the previous request for changes, the unresolved criteria did not change, and the assignee's handoff disputes no finding (no " +
			disputeMarker + " line). " + evidenceNote(r) + latestHandoff(in.handoff)
	}
	return ""
}

func evidenceNote(r rejection) string {
	if r.Evidence == 0 {
		return ""
	}
	return fmt.Sprintf("The assignee ran %d passing test commands without changing the code; they did not resolve the criteria. ", r.Evidence)
}

func latestHandoff(handoff string) string {
	if handoff == "" {
		return "The assignee sent no handoff text. "
	}
	return fmt.Sprintf("Assignee's latest handoff: %s ", sentence(handoff))
}

func blockers(results []CriterionResult) string {
	var found []string
	for _, r := range results {
		if r.Status == "BLOCKED" && r.Blocker != "" && r.Blocker != BlockerOwner && r.Blocker != BlockerDefect && r.Blocker != BlockerMissingEvidence {
			found = append(found, fmt.Sprintf("%s %s (%s)", r.ID, r.Blocker, quote(r.Evidence, maxQuotedEvidence)))
		}
	}
	if len(found) == 0 {
		return ""
	}
	return "Blockers: " + strings.Join(found, "; ") + ". "
}

func nextAction(view Execution) string {
	switch view.Phase {
	case PhaseInReview:
		if owner := ownerPending(view.Verification); len(owner) > 0 {
			return "verify " + strings.Join(owner, ", ") + " yourself, then accept the change or comment with guidance"
		}
		return "review the approved change, then accept it or comment with guidance"
	case PhaseStopped:
		return "retry to resume the work, or start fresh"
	}
	return cmp.Or(view.Error, "read the Execution Log, then retry or start fresh")
}

// usageSummary totals the provider-reported usage of the runs. Runs without a
// report are not estimated: the totals are then a lower bound and say so.
func usageSummary(runs []Run) string {
	a := aggregate(runs)
	if a.Reported == 0 && a.Partial == 0 {
		return fmt.Sprintf("Usage: no turn reported usage (0 of %d).", a.Finished)
	}
	text := fmt.Sprintf("Usage: input %d tokens (cache read %d, cache write %d), output %d tokens, reported by %d of %d turns",
		a.Input, a.CacheRead, a.CacheWrite, a.Output, a.Reported, a.Finished)
	if a.Partial > 0 {
		text += fmt.Sprintf(", partially by %d more", a.Partial)
	}
	if a.Reported < a.Finished {
		return text + "; partial, so the totals are a lower bound."
	}
	return text + "."
}

func value(n *int64) int64 {
	if n == nil {
		return 0
	}
	return *n
}

func list(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}

// sentence quotes agent text on one line and ends it as a sentence.
func sentence(text string) string {
	text = strings.Join(strings.Fields(quote(text, maxQuotedFindings)), " ")
	if text == "" || strings.HasSuffix(text, ".") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}
