package runtime

import (
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

type ParticipantInput struct {
	Agent         string
	AgentID       string
	Name          string
	Username      string
	Role          string
	Duty          runtimemodel.Duty
	Model         string
	KnowledgeRoot string
	Languages     []string
	Assigned      []string
	Workdir       string
}

type ObjectiveInput struct {
	ExecutionUID string
	Participants []ParticipantInput
}

type CreatedObjective struct {
	ID           string
	Participants map[string]string
}

const (
	ObjectiveActive    = "ACTIVE"
	ObjectiveDone      = "DONE"
	ObjectiveCancelled = "CANCELLED"
)
