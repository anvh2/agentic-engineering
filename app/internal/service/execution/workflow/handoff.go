package workflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// handOff makes the assignee's final response the handoff of exactly the
// captured snapshot: the runtime sends the reviewer the message, once. Only a
// turn that succeeded reaches it, and only a captured change is handed off. A
// response that reports a blocker hands nothing over.
func (s *Service) handOff(ctx context.Context, e *execution, report runtimeapi.TurnReport) error {
	if reason, blocked := blocker(report.FinalText); blocked {
		return escalation{fmt.Errorf("%w: %s: %s", erp.IssueHandoffIncomplete, e.assignee.profile.Name, quote(reason, maxBlockerBytes))}
	}
	s.mu.Lock()
	var snapshots []string
	changed := false
	for _, r := range e.view.Repositories {
		changed = changed || len(r.Files) > 0
		if r.SnapshotCommit != "" {
			snapshots = append(snapshots, r.Name+" "+r.SnapshotCommit)
		}
	}
	s.mu.Unlock()
	if !changed {
		return fmt.Errorf("%w: %s", erp.IssueNoChange, e.assignee.profile.Name)
	}
	text := handoffText(report.FinalText)
	err := s.mailbox.HandOff(ctx, collaborationapi.HandoffInput{
		ObjectiveID: e.view.ObjectiveID,
		TurnID:      report.TurnID,
		Reviewer:    e.reviewer.profile.Username,
		Body:        "Handoff: snapshot " + strings.Join(snapshots, ", ") + "\n\n" + text,
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.submitted, e.verdict, e.view.ApprovedReview = true, "", ""
	e.view.Submission = quote(text, collaborationapi.MaxSummaryBytes-len("…"))
	s.recordLocked(e, "handoff", e.assignee.profile.Name, "Handed off the implementation to @"+e.reviewer.profile.Username)
	return s.persistLocked(e)
}

// escalation marks the error that ends an attempt to ask the Director for a
// decision (CauseEscalation).
type escalation struct{ error }

func (e escalation) Unwrap() error { return e.error }

// blocker reports whether a final response reports a blocker: its first line
// that is not empty starts with blockerMarker. The reason is what follows it.
func blocker(final string) (string, bool) {
	for _, line := range strings.Split(final, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, blockerMarker) {
			return "", false
		}
		_, rest, _ := strings.Cut(final, blockerMarker)
		return strings.TrimSpace(rest), true
	}
	return "", false
}

// handoffText bounds a final response for the reviewer's context. The full
// text stays with the run. Disputes beyond the bound are kept, because the
// reviewer has to weigh each one.
func handoffText(final string) string {
	final = strings.TrimSpace(strings.ToValidUTF8(final, ""))
	if final == "" {
		return "The assignee gave no description of this change."
	}
	if len(final) <= maxHandoffBytes {
		return final
	}
	head := strings.ToValidUTF8(final[:maxHandoffBytes], "")
	if line := strings.LastIndexByte(head, '\n'); line > 0 {
		head = head[:line] // a dispute is never cut in two
	}
	disputes := disputeLines(final[len(head):])
	text := head + "\n[cut by the runtime]"
	if len(disputes) > 0 {
		text += "\n" + strings.Join(disputes[:min(len(disputes), maxQuotedLines)], "\n")
	}
	return text
}

// reviewFindings reads the latest blocking review from the store, the record
// of truth for reviews, formatted for a prompt.
func (s *Service) reviewFindings(ctx context.Context, e *execution) (string, error) {
	reviews, err := s.mailbox.ListReviews(ctx, e.view.ObjectiveID)
	if err != nil {
		return "", err
	}
	return latestFindings(reviews), nil
}

// assigneeHandoff returns the assignee's latest message after the given one,
// bounded, and every line of those messages that disputes a finding.
func (s *Service) assigneeHandoff(ctx context.Context, objectiveID, assignee string, after int64) (string, []string, error) {
	messages, err := s.mailbox.ListMessages(ctx, objectiveID, after, 0)
	if err != nil {
		return "", nil, err
	}
	var (
		latest  string
		dispute []string
	)
	for _, m := range messages {
		if m.From != assignee {
			continue
		}
		latest = m.Body
		dispute = append(dispute, disputeLines(m.Body)...)
	}
	return quote(latest, maxQuotedFindings), dispute[:min(len(dispute), maxQuotedLines)], nil
}

// blockerMarker starts the final response of a turn that could not finish.
const (
	blockerMarker   = "BLOCKED:"
	maxBlockerBytes = 1 << 10
)
