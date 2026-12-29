package workflow

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	EscalationDisputed = "DISPUTED"
	EscalationStalled  = "STALLED"
)

const (
	maxQuotedFindings = 1200
	maxQuotedLine     = 400
	maxQuotedLines    = 5
	maxSummaryFiles   = 10
	maxSummaryText    = 6000
	maxHistoryTurns   = 1000
	disputeMarker     = "DISPUTE:"
)

type summaryInputs struct {
	turns    []executionapi.Turn
	tests    executionapi.TestState
	findings string
	handoff  string
	dispute  []string
	checks   string
}

func repeatedRejection(disputed bool) string {
	if disputed {
		return EscalationDisputed
	}
	return EscalationStalled
}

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

func quote(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

func escalationText(r models.ExecutionRejection) string {
	if r.Escalated == EscalationDisputed {
		return "Escalated to the Director: the assignee disputed the findings and the reviewer rejected the unchanged change again. No further round was started"
	}
	return "Escalated to the Director: the reviewer rejected the unchanged change again. No further round was started"
}

func (s *service) turnHistory(ctx context.Context, e *execution) ([]executionapi.Turn, error) {
	turns, err := s.store.Turns(ctx, e.row.ID, maxHistoryTurns)
	if err != nil {
		s.log.WithName("Workflow.turnHistory").Error(err, "Store.Turns", "execution_id", e.row.ID)
		return nil, err
	}
	slices.Reverse(turns)
	return turns, nil
}

func (s *service) issueTurns(ctx context.Context, e *execution) ([]executionapi.Turn, error) {
	logger := s.log.WithName("Workflow.issueTurns").WithValues("issue_id", e.row.IssueID)
	rows, err := s.store.IssueExecutions(ctx, e.row.IssueID)
	if err != nil {
		logger.Error(err, "Store.IssueExecutions")
		return nil, err
	}
	var out []executionapi.Turn
	for _, row := range rows {
		turns, err := s.store.Turns(ctx, row.ID, maxHistoryTurns)
		if err != nil {
			logger.Error(err, "Store.Turns", "execution_id", row.ID)
			return nil, err
		}
		slices.Reverse(turns)
		out = append(out, turns...)
	}
	return out, nil
}

func (s *service) assigneeEvidence(ctx context.Context, e *execution, since int) (int, error) {
	turns, err := s.turnHistory(ctx, e)
	if err != nil {
		return 0, err
	}
	events, err := s.executionEvents(ctx, e.row.ID)
	if err != nil {
		return 0, err
	}
	later := slices.DeleteFunc(turns[min(since, len(turns)):], func(t executionapi.Turn) bool {
		return t.Participant.Duty != models.DutyAssignee
	})
	passed := 0
	for _, c := range commandsOf(events, later) {
		if c.Test && c.Succeeded {
			passed++
		}
	}
	return passed, nil
}

func (s *service) readSummaryInputs(ctx context.Context, e *execution) summaryInputs {
	s.mu.Lock()
	var escalated *models.ExecutionRejection
	if rejection := e.row.Metadata.Rejection; rejection != nil && rejection.Escalated != "" {
		copied := *rejection
		escalated = &copied
	}
	s.mu.Unlock()
	readCtx, cancel := s.checkpointContext(ctx)
	defer cancel()
	var in summaryInputs
	turns, err := s.issueTurns(readCtx, e)
	if err == nil {
		in.turns = turns
	}
	if lineage, err := s.lineage(readCtx, e.row); err == nil {
		if recorded, err := s.history(readCtx, lineage); err == nil {
			in.tests = recorded.checks("").Tests
			in.checks = verificationActivity(recorded)
		}
	}
	review, err := s.openReview(readCtx, e)
	if err != nil {
		in.findings = "unavailable, the reviews could not be read"
	} else if review != nil {
		summary, _ := reviewText(review)
		in.findings = quote(summary, maxQuotedFindings)
	}
	if escalated != nil {
		if in.handoff, in.dispute, err = s.assigneeHandoff(readCtx, e, escalated.SinceMessageID); err != nil {
			in.handoff = "unavailable, the messages could not be read"
		}
	}
	return in
}

func (s *service) summarizeLocked(ctx context.Context, e *execution, in summaryInputs) {
	metadata := e.row.Metadata
	digest := sha256.Sum256(fmt.Appendf(nil, "%d|%s|%s|%s", e.attempt.Number, e.row.Phase, metadata.Error, metadata.ApprovedReview))
	key := "summary-" + hex.EncodeToString(digest[:8])
	if metadata.SummaryKey == key {
		return
	}
	view := s.snapshot(e)
	view.Runs = in.turns
	e.row.Metadata.SummaryKey = key
	s.notice(ctx, e, key, executionSummary(view, s.maxRounds, in))
}

func executionSummary(view executionapi.Execution, maxRounds int, in summaryInputs) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Execution summary, attempt %d. ", view.Attempt)
	switch view.Phase {
	case models.ExecutionPhaseInReview:
		b.WriteString("Outcome: IN_REVIEW, the implementation was independently approved. ")
	case models.ExecutionPhaseStopped:
		b.WriteString(stoppedOutcome(view.Metadata.Cause))
	default:
		fmt.Fprintf(&b, "Outcome: %s: %s. ", view.Phase, cmp.Or(view.Metadata.Error, "no reason was recorded"))
	}
	fmt.Fprintf(&b, "Review rounds: %d of %d. ", view.Metadata.ReviewRounds, maxRounds)
	b.WriteString(completedWork(view))
	b.WriteString(observedTests(in.tests))
	b.WriteString(in.checks)
	b.WriteString(turnTiming(currentRuns(view)))
	if view.Phase != models.ExecutionPhaseInReview && in.findings != "" {
		fmt.Fprintf(&b, "Unresolved findings (latest review requesting changes): %s ", sentence(in.findings))
	}
	if view.Metadata.Rejection != nil {
		b.WriteString(positions(*view.Metadata.Rejection, in))
	}
	fmt.Fprintf(&b, "Director: %s. ", nextAction(view))
	b.WriteString(usageSummary(aggregate(currentRuns(view))))
	return quote(b.String(), maxSummaryText)
}

func stoppedOutcome(cause models.ExecutionCause) string {
	if cause == models.ExecutionCauseOwnerStop {
		return "Outcome: STOPPED by the Director before completion. "
	}
	if cause == models.ExecutionCauseShutdown {
		return "Outcome: STOPPED because the application shut down before completion. "
	}
	return "Outcome: STOPPED before completion; no owner stop was recorded. "
}

func completedWork(view executionapi.Execution) string {
	var b strings.Builder
	runs := currentRuns(view)
	totals := aggregate(runs)
	parts := make([]string, 0, len(totals.Purposes))
	for _, p := range totals.Purposes {
		parts = append(parts, fmt.Sprintf("%s %d", p.Purpose, p.Turns))
	}
	fmt.Fprintf(&b, "Completed: %d turns", len(runs))
	if len(parts) > 0 {
		fmt.Fprintf(&b, " (%s)", strings.Join(parts, ", "))
	}
	for _, r := range view.Repositories {
		if len(r.Checkout.Files) == 0 {
			continue
		}
		files := make([]string, 0, maxSummaryFiles)
		for _, f := range r.Checkout.Files[:min(len(r.Checkout.Files), maxSummaryFiles)] {
			files = append(files, f.Path)
		}
		more := ""
		if len(r.Checkout.Files) > len(files) {
			more = fmt.Sprintf(" and %d more", len(r.Checkout.Files)-len(files))
		}
		fmt.Fprintf(&b, "; %s changed %d files: %s%s", r.Name, len(r.Checkout.Files), strings.Join(files, ", "), more)
	}
	if view.Metadata.ApprovedReview != "" {
		fmt.Fprintf(&b, "; approved review %s", view.Metadata.ApprovedReview)
	}
	b.WriteString(". ")
	if earlier := len(view.Runs) - len(runs); earlier > 0 {
		fmt.Fprintf(&b, "Earlier attempts: %d turns, kept as history and not counted here. ", earlier)
	}
	return b.String()
}

// observedTests says what the runtime saw of the tests, which is not what an
// agent reported about them.
func observedTests(state executionapi.TestState) string {
	switch state {
	case executionapi.TestStatePassed:
		return "Tests observed by the runtime: the last runs passed. "
	case executionapi.TestStateFailed:
		return "Tests observed by the runtime: the last run of a test FAILED. "
	case executionapi.TestStateStale:
		return "Tests observed by the runtime: files changed after the last run, so its result is out of date. "
	case executionapi.TestStateMissing:
		return "Tests observed by the runtime: none. "
	case executionapi.TestStateUnknown:
		return "Tests observed by the runtime: a test ran, its result was not observed. "
	}
	return ""
}

func positions(r models.ExecutionRejection, in summaryInputs) string {
	if r.Escalated == EscalationDisputed {
		return fmt.Sprintf("Disagreement. Assignee: %s Reviewer, keeping its findings after weighing the dispute: %s ",
			sentence(strings.Join(in.dispute, " | ")), sentence(cmp.Or(in.findings, "no findings text was recorded"))) + evidenceNote(r)
	}
	if r.Escalated == EscalationStalled {
		return "No progress: the content is unchanged since the previous request for changes, the assignee's handoff disputes no finding (no " +
			disputeMarker + " line). " + evidenceNote(r) + latestHandoff(in.handoff)
	}
	return ""
}

func evidenceNote(r models.ExecutionRejection) string {
	if r.Evidence == 0 {
		return ""
	}
	return fmt.Sprintf("The assignee ran %d passing test commands without changing the code; the reviewer still requested changes. ", r.Evidence)
}

func latestHandoff(handoff string) string {
	if handoff == "" {
		return "The assignee sent no handoff text. "
	}
	return fmt.Sprintf("Assignee's latest handoff: %s ", sentence(handoff))
}

func nextAction(view executionapi.Execution) string {
	if view.Phase == models.ExecutionPhaseInReview {
		return "review the approved change, then accept it or comment with guidance"
	}
	if view.Phase == models.ExecutionPhaseStopped {
		return "retry to resume the work, continue it with other agents, or start fresh"
	}
	return cmp.Or(view.Metadata.Error, "read the Execution Log, then retry or start fresh")
}

func usageSummary(a executionapi.Aggregate) string {
	if a.Reported == 0 && a.Input == 0 && a.Output == 0 {
		return fmt.Sprintf("Usage: no turn reported usage (0 of %d).", a.Finished)
	}
	text := fmt.Sprintf("Usage: input %d tokens (cache read %d, cache write %d), output %d tokens, reported by %d of %d turns",
		a.Input, a.CacheRead, a.CacheWrite, a.Output, a.Reported, a.Finished)
	if a.Reported < a.Finished {
		return text + "; partial, so the totals are a lower bound."
	}
	return text + "."
}

func sentence(text string) string {
	text = strings.Join(strings.Fields(quote(text, maxQuotedFindings)), " ")
	if text == "" || strings.HasSuffix(text, ".") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}
