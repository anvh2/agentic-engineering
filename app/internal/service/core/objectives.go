package core

import (
	"context"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"path/filepath"
	"regexp"
	"strings"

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
	Duty          Duty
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
		return ObjectiveRecord{}, invalid("an execution is required")
	}
	if len(in.Participants) == 0 {
		return ObjectiveRecord{}, invalid("at least one participant is required")
	}
	objectiveID, err := newID("obj")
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
				return invalid("unsupported harness %q", p.Agent)
			}
			if strings.TrimSpace(p.Role) == "" {
				return invalid("participant role is required")
			}
			if !filepath.IsAbs(p.Workdir) {
				return invalid("participant workdir must be absolute")
			}
			h := usernameFor(p.Agent, p.Role) // legacy sessions
			if p.AgentID != "" {
				if len(p.AgentID) > 128 || strings.TrimSpace(p.AgentID) != p.AgentID ||
					strings.TrimSpace(p.Name) == "" || !participantHandlePattern.MatchString(p.Username) {
					return invalid("valid Team agent ID, name and handle are required")
				}
				if seenAgentIDs[p.AgentID] {
					return invalid("Team agent %q assigned twice", p.AgentID)
				}
				seenAgentIDs[p.AgentID] = true
				h = p.Username
				if !filepath.IsAbs(p.KnowledgeRoot) {
					return invalid("Team agent knowledge source must be an absolute path")
				}
			}
			if h == UsernameHuman || h == UsernameSystem {
				return invalid("reserved handle %q", h)
			}
			if _, dup := rec.Participants[h]; dup {
				return invalid("duplicate participant %q", h)
			}
			id, err := newID("par")
			if err != nil {
				return err
			}
			rec.Participants[h] = id
			participant := ParticipantRecord{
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
func (s *Service) GetObjective(ctx context.Context, p Principal) (ObjectiveView, error) {
	var view ObjectiveView
	err := s.tx(ctx, func(tx store.Coordination) error {
		if err := s.requireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		var err error
		view, err = tx.FindObjective(ctx, p.ObjectiveID)
		if err != nil {
			return err
		}
		view.You = Participant{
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
	counts := map[Duty]int{}
	for _, p := range participants {
		if p.Duty != "" && p.Duty != DutyAssignee && p.Duty != DutyReviewer {
			return invalid("unknown duty %q", p.Duty)
		}
		counts[p.Duty]++
	}
	if counts[DutyReviewer] > 1 || counts[DutyAssignee] > 1 {
		return invalid("an objective has at most one assignee and one reviewer")
	}
	if counts[DutyReviewer] == 1 && counts[DutyAssignee] == 0 {
		return invalid("a reviewer requires an independent assignee")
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
