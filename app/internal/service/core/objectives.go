package core

import (
	"context"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// CreateProject is a trusted (desktop) operation.
func (s *Service) CreateProject(ctx context.Context, name, description string) (Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Project{}, invalid("project name is required")
	}
	id, err := newID("prj")
	if err != nil {
		return Project{}, err
	}
	p := Project{ID: id, Name: name, Description: description}
	err = s.store.InsertProject(ctx, p, s.now())
	return p, s.translate(ctx, "create project", err)
}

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

// TaskInput seeds a task. Agents may add none in M1; tasks come from the
// Director or a planning turn through trusted calls.
type TaskInput struct {
	Title       string
	Description string
}

// ObjectiveInput is what the Director submits.
type ObjectiveInput struct {
	ProjectID          string
	Title              string
	Description        string
	AcceptanceCriteria string
	Participants       []ParticipantInput
	Tasks              []TaskInput
	// WakeBudget is how many automatic wakes (a message waking an idle agent)
	// the Director authorizes for this objective. Zero disables automatic
	// wakes: agents then run only when the Director starts a turn. The budget
	// is what stops two agents from looping on each other unattended.
	WakeBudget int
}

// ObjectiveRecord is the trusted view returned on creation.
type ObjectiveRecord struct {
	ID           string
	Participants map[string]string // handle -> participant id
	Tasks        []Task
}

// CreateObjective is a trusted (desktop) operation.
func (s *Service) CreateObjective(ctx context.Context, in ObjectiveInput) (ObjectiveRecord, error) {
	if strings.TrimSpace(in.Title) == "" {
		return ObjectiveRecord{}, invalid("objective title is required")
	}
	if len(in.Participants) == 0 {
		return ObjectiveRecord{}, invalid("at least one participant is required")
	}
	budget := in.WakeBudget
	if budget < 0 {
		return ObjectiveRecord{}, invalid("wake budget must not be negative")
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
	objective := coordination.Objective{
		ID:                 rec.ID,
		ProjectID:          in.ProjectID,
		Title:              in.Title,
		Description:        in.Description,
		AcceptanceCriteria: in.AcceptanceCriteria,
		WakeBudget:         budget,
	}
	err = s.tx(ctx, func(tx store.Coordination) error {
		if err := tx.RequireProject(ctx, in.ProjectID); err != nil {
			return err
		}
		if err := tx.InsertObjective(ctx, objective, now); err != nil {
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
		for _, t := range in.Tasks {
			if strings.TrimSpace(t.Title) == "" {
				return invalid("task title is required")
			}
			taskID, err := newID("tsk")
			if err != nil {
				return err
			}
			task := Task{
				ID:          taskID,
				ObjectiveID: rec.ID,
				Title:       t.Title,
				Description: t.Description,
				Status:      TaskOpen,
				Revision:    1,
				UpdatedAt:   now,
			}
			if err := tx.InsertTask(ctx, task); err != nil {
				return err
			}
			rec.Tasks = append(rec.Tasks, task)
		}
		return nil
	})
	if err != nil {
		return ObjectiveRecord{}, s.translate(ctx, "create objective", err)
	}
	return rec, nil
}

// GetObjective returns the caller's objective with participants and tasks.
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
		if err != nil {
			return err
		}
		view.Tasks, err = tx.ListTasks(ctx, p.ObjectiveID)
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

// Objective statuses a finished execution settles an objective to.
const (
	ObjectiveDone      = "DONE"
	ObjectiveCancelled = "CANCELLED"
)

// SettleObjective ends an objective whose execution is over for good: DONE
// after the Director accepted it, CANCELLED when a fresh start abandoned it. Its
// sessions are closed with it, so no turn can resume them; the turns, usage,
// messages and reviews stay stored. Settling twice is harmless, and an objective
// with a running turn is refused with ErrConflict.
func (s *Service) SettleObjective(ctx context.Context, objectiveID, status string) error {
	if status != ObjectiveDone && status != ObjectiveCancelled {
		return invalid("an objective settles to %s or %s", ObjectiveDone, ObjectiveCancelled)
	}
	err := s.tx(ctx, func(tx store.Coordination) error {
		return tx.SettleObjective(ctx, objectiveID, status, s.now())
	})
	return s.translate(ctx, "settle objective", err)
}
