package runtime

import (
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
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
	Duty          runtimemodel.Duty
	Model         string
	KnowledgeRoot string
	Languages     []string
	Assigned      []string
	Workdir       string
}

// ObjectiveInput is what the Director submits.
type ObjectiveInput struct {
	// ExecutionUID names the execution the new generation belongs to. The
	// execution must be stored.
	ExecutionUID string
	Participants []ParticipantInput
}

// CreatedObjective is the trusted view returned on creation.
type CreatedObjective struct {
	ID           string
	Participants map[string]string // handle -> participant id
}

// Objective statuses derived from the execution: ACTIVE while the generation
// is the execution's current one and not accepted, DONE once the Director
// accepted it, CANCELLED when a fresh start replaced it.
const (
	ObjectiveActive    = "ACTIVE"
	ObjectiveDone      = "DONE"
	ObjectiveCancelled = "CANCELLED"
)
