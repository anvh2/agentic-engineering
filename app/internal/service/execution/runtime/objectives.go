package runtime

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// ParticipantInput assigns an agent in a role. Workdir is the worktree the
// participant's sessions run in; it must be absolute.
type ParticipantInput struct {
	Agent    string // native harness: claude or codex
	AgentID  string
	Name     string
	Username string
	Role     string
	// Duty assigns implementation or independent review. An objective with a
	// reviewer needs exactly one assignee and cannot be accepted without that
	// reviewer's approval.
	Duty          coordination.Duty
	Model         string
	KnowledgeRoot string
	Languages     []string
	Assigned      []string
	Workdir       string
}

var participantHandlePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

// ObjectiveInput is what the Director submits.
type ObjectiveInput struct {
	// ExecutionUID names the execution the new generation belongs to. The
	// execution must be stored.
	ExecutionUID string
	Participants []ParticipantInput
}

// ObjectiveRecord is the trusted view returned on creation.
type ObjectiveRecord struct {
	ID           string
	Participants map[string]string // handle -> participant id
}

// CreateObjective is a trusted (desktop) operation.
func (s *Service) CreateObjective(ctx context.Context, in ObjectiveInput) (ObjectiveRecord, error) {
	if strings.TrimSpace(in.ExecutionUID) == "" {
		return ObjectiveRecord{}, erp.Invalidf("an execution is required")
	}
	if len(in.Participants) == 0 {
		return ObjectiveRecord{}, erp.Invalidf("at least one participant is required")
	}
	objectiveID, err := ident.New("obj")
	if err != nil {
		return ObjectiveRecord{}, err
	}
	rec := ObjectiveRecord{ID: objectiveID, Participants: map[string]string{}}
	now := s.now()
	if err := validateDuties(in.Participants); err != nil {
		return ObjectiveRecord{}, err
	}
	err = s.tx(ctx, func(tx store.Coordination) error {
		if err := tx.InsertGeneration(ctx, in.ExecutionUID, rec.ID); err != nil {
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
			if h == coordination.UsernameHuman || h == coordination.UsernameSystem {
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
			participant := coordination.ParticipantRecord{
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
		return ObjectiveRecord{}, s.translate(ctx, "create objective", err)
	}
	return rec, nil
}

// GetObjective returns the caller's objective with its participants.
func (s *Service) GetObjective(ctx context.Context, p coordination.Principal) (coordination.ObjectiveView, error) {
	var view coordination.ObjectiveView
	err := s.tx(ctx, func(tx store.Coordination) error {
		if err := s.RequireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		var err error
		view, err = tx.FindObjective(ctx, p.ObjectiveID)
		if err != nil {
			return err
		}
		view.You = coordination.Participant{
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
	// Deprecated alias for agents written before DB-19.
	view.You.Handle = view.You.Username
	for i := range view.Participants {
		view.Participants[i].Handle = view.Participants[i].Username
	}
	return view, s.translate(ctx, "get objective", err)
}

func validateDuties(participants []ParticipantInput) error {
	counts := map[coordination.Duty]int{}
	for _, p := range participants {
		if p.Duty != "" && p.Duty != coordination.DutyAssignee && p.Duty != coordination.DutyReviewer {
			return erp.Invalidf("unknown duty %q", p.Duty)
		}
		counts[p.Duty]++
	}
	if counts[coordination.DutyReviewer] > 1 || counts[coordination.DutyAssignee] > 1 {
		return erp.Invalidf("an objective has at most one assignee and one reviewer")
	}
	if counts[coordination.DutyReviewer] == 1 && counts[coordination.DutyAssignee] == 0 {
		return erp.Invalidf("a reviewer requires an independent assignee")
	}
	return nil
}

// Objective statuses derived from the execution: ACTIVE while the generation
// is the execution's current one and not accepted, DONE once the Director
// accepted it, CANCELLED when a fresh start replaced it.
const (
	ObjectiveActive    = "ACTIVE"
	ObjectiveDone      = "DONE"
	ObjectiveCancelled = "CANCELLED"
)

// SettleObjective closes the sessions of a generation whose execution is over
// for good, so no turn can resume them; the turns, usage, messages and reviews
// stay stored. Settling twice is harmless, and a generation with a running turn
// is refused with ErrConflict.
func (s *Service) SettleObjective(ctx context.Context, objectiveID string) error {
	err := s.tx(ctx, func(tx store.Coordination) error {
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
	err := s.tx(ctx, func(tx store.Coordination) error {
		view, err := tx.FindObjective(ctx, objectiveID)
		if err != nil {
			return err
		}
		if view.Status == ObjectiveDone {
			return nil
		}
		if err := collaboration.RequireReviewApproval(ctx, tx, objectiveID); err != nil {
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
	err := s.tx(ctx, func(tx store.Coordination) error {
		now := s.now()
		if err := tx.SettleObjective(ctx, objectiveID, now); err != nil {
			return err
		}
		return tx.MarkObjectiveAccepted(ctx, objectiveID, now)
	})
	return s.translate(ctx, "settle accepted objective", err)
}
