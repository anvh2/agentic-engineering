package workflow

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"

	store "github.com/anvh2/agentic-engineering/app/internal/store"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

var errUnreadable = errors.New("unreadable execution record")

func (s *Service) quarantine(ctx context.Context, record store.ExecutionCheckpoint, cause error) error {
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
		Messages:     []collaborationapi.ConversationMessage{},
		Reviews:      []collaborationapi.Review{},
	}
	return nil
}

func (s *Service) Quarantined() []string {
	ids := make([]string, 0, len(s.quarantined))
	for id := range s.quarantined {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (s *Service) readable(issueID string) error {
	if _, aside := s.quarantined[issueID]; aside {
		return erp.IssueRecordUnreadable
	}
	return nil
}
