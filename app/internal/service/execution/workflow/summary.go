package workflow

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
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
	disputeMarker     = "DISPUTE:"
)

type summaryInputs struct {
	usage    string
	findings string
	handoff  string
	dispute  []string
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

func assigneeEvidence(view workflowapi.Execution, since int) int {
	turns := map[string]bool{}
	for _, run := range view.Runs[min(since, len(view.Runs)):] {
		if run.Duty == runtimemodel.DutyAssignee {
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

func quote(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

func escalationText(r rejection) string {
	if r.Escalated == EscalationDisputed {
		return "Escalated to the Director: the assignee disputed the findings and the reviewer rejected the unchanged change again. No further round was started"
	}
	return "Escalated to the Director: the reviewer rejected the unchanged change again. No further round was started"
}

func (s *Service) summarizeLocked(e *execution, in summaryInputs) {
	key := fmt.Sprintf("%d|%s|%s|%s", e.view.Attempt, e.view.Phase, e.view.Error, e.view.ApprovedReview)
	if e.summarized == key {
		return
	}
	e.summarized = key
	s.recordLocked(e, "summary", "Runtime", executionSummary(e.view, e.rejection, s.maxRounds, in))
}

func (s *Service) readSummaryInputs(ctx context.Context, e *execution) summaryInputs {
	s.mu.Lock()
	view := workflowapi.Execution{Attempt: e.view.Attempt, Runs: slices.Clone(e.view.Runs)}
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
	if reviews, err := s.mailbox.ListReviews(readCtx, objectiveID); err != nil {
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

func (s *Service) recordedUsage(ctx context.Context, view workflowapi.Execution, objectives []string) string {
	known := make(map[string]bool, len(view.Runs))
	for _, run := range view.Runs {
		known[run.TurnID] = true
	}
	var turns []runtimeapi.TurnSummary
	for _, objectiveID := range objectives {
		recorded, err := s.runtime.ListTurns(ctx, objectiveID, collaborationapi.MaxReadLimit)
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

func executionSummary(view workflowapi.Execution, last *rejection, maxRounds int, in summaryInputs) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Execution summary, attempt %d. ", view.Attempt)
	switch view.Phase {
	case workflowapi.PhaseInReview:
		b.WriteString("Outcome: IN_REVIEW, the implementation was independently approved. ")
	case workflowapi.PhaseStopped:
		b.WriteString(stoppedOutcome(view.Cause))
	default:
		fmt.Fprintf(&b, "Outcome: %s: %s. ", view.Phase, cmp.Or(view.Error, "no reason was recorded"))
	}
	fmt.Fprintf(&b, "Review rounds: %d of %d. ", view.ReviewRounds, maxRounds)
	b.WriteString(completedWork(view))
	if view.Phase != workflowapi.PhaseInReview && in.findings != "" {
		fmt.Fprintf(&b, "Unresolved findings (latest review requesting changes): %s ", sentence(in.findings))
	}
	if last != nil {
		b.WriteString(positions(*last, in))
	}
	fmt.Fprintf(&b, "Director: %s. ", nextAction(view))
	b.WriteString(in.usage)
	return quote(b.String(), maxSummaryText)
}

func stoppedOutcome(cause workflowapi.Cause) string {
	switch cause {
	case workflowapi.CauseOwnerStop:
		return "Outcome: STOPPED by the Director before completion. "
	case workflowapi.CauseShutdown:
		return "Outcome: STOPPED because the application shut down before completion. "
	}
	return "Outcome: STOPPED before completion; no owner stop was recorded. "
}

func completedWork(view workflowapi.Execution) string {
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

func positions(r rejection, in summaryInputs) string {
	switch r.Escalated {
	case EscalationDisputed:
		return fmt.Sprintf("Disagreement. Assignee: %s Reviewer, keeping its findings after weighing the dispute: %s ",
			sentence(strings.Join(in.dispute, " | ")), sentence(cmp.Or(in.findings, "no findings text was recorded"))) + evidenceNote(r)
	case EscalationStalled:
		return "No progress: the content is unchanged since the previous request for changes, the assignee's handoff disputes no finding (no " +
			disputeMarker + " line). " + evidenceNote(r) + latestHandoff(in.handoff)
	}
	return ""
}

func evidenceNote(r rejection) string {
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

func nextAction(view workflowapi.Execution) string {
	switch view.Phase {
	case workflowapi.PhaseInReview:
		return "review the approved change, then accept it or comment with guidance"
	case workflowapi.PhaseStopped:
		return "retry to resume the work, or start fresh"
	}
	return cmp.Or(view.Error, "read the Execution Log, then retry or start fresh")
}

func usageSummary(runs []workflowapi.Run) string {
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

func sentence(text string) string {
	text = strings.Join(strings.Fields(quote(text, maxQuotedFindings)), " ")
	if text == "" || strings.HasSuffix(text, ".") || strings.HasSuffix(text, "…") {
		return text
	}
	return text + "."
}
