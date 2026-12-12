package runtime

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var participantHandlePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

// CreateObjective is a trusted (desktop) operation.
func (s *Service) CreateObjective(ctx context.Context, in runtimeapi.ObjectiveInput) (runtimeapi.ObjectiveRecord, error) {
	if strings.TrimSpace(in.ExecutionUID) == "" {
		return runtimeapi.ObjectiveRecord{}, erp.Invalidf("an execution is required")
	}
	if len(in.Participants) == 0 {
		return runtimeapi.ObjectiveRecord{}, erp.Invalidf("at least one participant is required")
	}
	objectiveID, err := ident.New("obj")
	if err != nil {
		return runtimeapi.ObjectiveRecord{}, err
	}
	rec := runtimeapi.ObjectiveRecord{ID: objectiveID, Participants: map[string]string{}}
	now := s.now()
	if err := validateDuties(in.Participants); err != nil {
		return runtimeapi.ObjectiveRecord{}, err
	}
	err = s.tx(ctx, func(tx store.Tx) error {
		if err := tx.SetGeneration(ctx, in.ExecutionUID, rec.ID); err != nil {
			return err
		}
		seenAgentIDs := make(map[string]bool, len(in.Participants))
		for _, p := range in.Participants {
			// Callers written before UPPER_SNAKE_CASE (DB-20) still send lower case.
			p.Agent = strings.ToUpper(strings.TrimSpace(p.Agent))
			if p.Agent != string(agent.Claude) && p.Agent != string(agent.Codex) {
				return erp.Invalidf("unsupported harness %q", p.Agent)
			}
			if strings.TrimSpace(p.Role) == "" {
				return erp.Invalidf("participant role is required")
			}
			if !filepath.IsAbs(p.Workdir) {
				return erp.Invalidf("participant workdir must be absolute")
			}
			h := usernameFor(p.Agent, p.Role) // legacy sessions
			if p.AgentID != "" {
				if len(p.AgentID) > 128 || strings.TrimSpace(p.AgentID) != p.AgentID ||
					strings.TrimSpace(p.Name) == "" || !participantHandlePattern.MatchString(p.Username) {
					return erp.Invalidf("valid Team agent ID, name and handle are required")
				}
				if seenAgentIDs[p.AgentID] {
					return erp.Invalidf("Team agent %q assigned twice", p.AgentID)
				}
				seenAgentIDs[p.AgentID] = true
				h = p.Username
				if !filepath.IsAbs(p.KnowledgeRoot) {
					return erp.Invalidf("Team agent knowledge source must be an absolute path")
				}
			}
			if h == runtimemodel.UsernameHuman || h == runtimemodel.UsernameSystem {
				return erp.Invalidf("reserved handle %q", h)
			}
			if _, dup := rec.Participants[h]; dup {
				return erp.Invalidf("duplicate participant %q", h)
			}
			id, err := ident.New("par")
			if err != nil {
				return err
			}
			rec.Participants[h] = id
			participant := runtimemodel.ParticipantRecord{
				ID:            id,
				ObjectiveID:   rec.ID,
				ExecutionUID:  in.ExecutionUID,
				Username:      h,
				Agent:         p.Agent,
				AgentID:       p.AgentID,
				Name:          p.Name,
				Role:          p.Role,
				Duty:          p.Duty,
				Model:         p.Model,
				KnowledgeRoot: p.KnowledgeRoot,
				Languages:     p.Languages,
				Assigned:      p.Assigned,
				Workdir:       p.Workdir,
			}
			if err := tx.InsertParticipant(ctx, participant, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return runtimeapi.ObjectiveRecord{}, s.translate(ctx, "create objective", err)
	}
	return rec, nil
}

// GetObjective returns the caller's objective with its participants.
func (s *Service) GetObjective(ctx context.Context, p runtimemodel.Principal) (runtimemodel.ObjectiveView, error) {
	var view runtimemodel.ObjectiveView
	err := s.tx(ctx, func(tx store.Tx) error {
		if err := s.RequireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		var err error
		view, err = tx.FindObjective(ctx, p.ObjectiveID)
		if err != nil {
			return err
		}
		view.You = runtimemodel.Participant{
			Username: p.Username,
			Agent:    p.Agent,
			AgentID:  p.AgentID,
			Name:     p.AgentName,
			Role:     p.Role,
			Duty:     p.Duty,
		}
		view.Participants, err = tx.ListObjectiveParticipants(ctx, p.ObjectiveID)
		return err
	})
	return view, s.translate(ctx, "get objective", err)
}

func validateDuties(participants []runtimeapi.ParticipantInput) error {
	counts := map[runtimemodel.Duty]int{}
	for _, p := range participants {
		if p.Duty != "" && p.Duty != runtimemodel.DutyAssignee && p.Duty != runtimemodel.DutyReviewer {
			return erp.Invalidf("unknown duty %q", p.Duty)
		}
		counts[p.Duty]++
	}
	if counts[runtimemodel.DutyReviewer] > 1 || counts[runtimemodel.DutyAssignee] > 1 {
		return erp.Invalidf("an objective has at most one assignee and one reviewer")
	}
	if counts[runtimemodel.DutyReviewer] == 1 && counts[runtimemodel.DutyAssignee] == 0 {
		return erp.Invalidf("a reviewer requires an independent assignee")
	}
	return nil
}

// SettleObjective closes the sessions of a generation whose execution is over
// for good, so no turn can resume them; the turns, usage, messages and reviews
// stay stored. Settling twice is harmless, and a generation with a running turn
// is refused with ErrConflict.
func (s *Service) SettleObjective(ctx context.Context, objectiveID string) error {
	err := s.tx(ctx, func(tx store.Tx) error {
		return tx.SettleObjective(ctx, objectiveID, s.now())
	})
	return s.translate(ctx, "settle objective", err)
}

// AcceptObjective is the trusted record of the Director's acceptance. In one
// transaction it requires that approved is the objective's latest review and an
// approval, closes the sessions of the generation and records the acceptance.
// The recorded acceptance is what recovery reads when the application stopped
// during an acceptance. While a turn of the objective runs it is refused,
// because an agent is still working. Accepting an objective already DONE
// changes nothing.
func (s *Service) AcceptObjective(ctx context.Context, objectiveID, approved string) error {
	err := s.tx(ctx, func(tx store.Tx) error {
		view, err := tx.FindObjective(ctx, objectiveID)
		if err != nil {
			return err
		}
		if view.Status == runtimeapi.ObjectiveDone {
			return nil
		}
		if err := requireReviewApproval(ctx, tx, objectiveID); err != nil {
			return err
		}
		reviews, err := tx.ListReviews(ctx, objectiveID)
		if err != nil {
			return err
		}
		if len(reviews) == 0 || reviews[len(reviews)-1].ID != approved {
			return erp.Conflictf("the latest review changed")
		}
		now := s.now()
		if err := tx.SettleObjective(ctx, objectiveID, now); err != nil {
			return err
		}
		return tx.MarkObjectiveAccepted(ctx, objectiveID, now)
	})
	return s.translate(ctx, "accept objective", err)
}

// ObjectiveStatus returns ACTIVE, DONE or CANCELLED.
func (s *Service) ObjectiveStatus(ctx context.Context, objectiveID string) (string, error) {
	view, err := s.store.FindObjective(ctx, objectiveID)
	return view.Status, s.translate(ctx, "read objective", err)
}

// SettleAccepted records the Director's acceptance of an execution whose
// objective an earlier version left open, and settles it, in one transaction.
// Recovery calls it for an execution that is accepted: acceptance itself goes
// through AcceptObjective, which also requires the approving review. Repeating
// it changes nothing.
func (s *Service) SettleAccepted(ctx context.Context, objectiveID string) error {
	err := s.tx(ctx, func(tx store.Tx) error {
		now := s.now()
		if err := tx.SettleObjective(ctx, objectiveID, now); err != nil {
			return err
		}
		return tx.MarkObjectiveAccepted(ctx, objectiveID, now)
	})
	return s.translate(ctx, "settle accepted objective", err)
}

// requireReviewApproval enforces independent approval before acceptance.
func requireReviewApproval(ctx context.Context, tx store.Tx, objectiveID string) error {
	reviewers, err := tx.CountReviewers(ctx, objectiveID)
	if err != nil {
		return err
	}
	if reviewers == 0 {
		return nil
	}
	verdict, err := tx.FindLatestVerdict(ctx, objectiveID)
	if errors.Is(err, store.ErrMissing) {
		return erp.Conflictf("independent review is missing")
	}
	if err != nil {
		return err
	}
	if verdict != collmodel.VerdictApproved {
		return erp.Conflictf("independent review requested changes")
	}
	return nil
}
