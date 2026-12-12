package workflow

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
)

// errUnreadable marks a stored execution whose own content cannot be used. The
// database answered correctly, so only this execution is affected. A failure to
// read or write the database is never marked with it and still stops startup.
var errUnreadable = errors.New("unreadable execution record")

// quarantine sets one unreadable execution aside so that the others can start.
// The record is not changed: nothing resumes, retries, stops, accepts or
// delivers it, and a later start that can read it restores it as usual. Only
// startup calls it, before the service is shared.
func (s *Service) quarantine(ctx context.Context, record wfmodel.ExecutionCheckpoint, cause error) error {
	// The log names the record but never prints its content.
	s.log.Error(cause, "execution set aside", "issue_id", record.IssueUID, "execution", record.UID, "phase", record.Phase,
		"attempt", record.Attempt, "version", record.Version, "bytes", len(record.Data), "sha256", fmt.Sprintf("%x", sha256.Sum256(record.Data)))
	issue, err := s.board.WorkingIssue(ctx, record.IssueUID)
	if err != nil {
		return fmt.Errorf("read the issue of execution %s: %w", record.UID, err)
	}
	s.quarantined[record.IssueUID] = workflowapi.Execution{
		IssueID:      record.IssueUID,
		IssueKey:     issue.IssueKey,
		ProjectID:    issue.Project,
		Title:        issue.Title,
		Phase:        workflowapi.PhaseQuarantined,
		Detail:       fmt.Sprintf("Set aside at startup. The stored record says %s, attempt %d.", record.Phase, record.Attempt),
		Error:        erp.IssueRecordUnreadable.Error(),
		Attempt:      record.Attempt,
		ObjectiveID:  record.ObjectiveID,
		Repositories: []workflowapi.RepositoryState{},
		Runs:         []workflowapi.Run{},
		Commands:     []workflowapi.Command{},
		Activity:     []workflowapi.Activity{},
		Messages:     []collmodel.ConversationMessage{},
		Reviews:      []collmodel.Review{},
	}
	return nil
}

// Quarantined lists the issues whose execution was set aside at startup.
func (s *Service) Quarantined() []string {
	ids := make([]string, 0, len(s.quarantined))
	for id := range s.quarantined {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// readable refuses every action on an issue whose execution was set aside.
func (s *Service) readable(issueID string) error {
	if _, aside := s.quarantined[issueID]; aside {
		return erp.IssueRecordUnreadable
	}
	return nil
}
