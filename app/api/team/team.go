package team

import (
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Agent struct {
	models.Agent
	Role models.Role `json:"role"`
}

type Activity struct {
	AgentID    int64     `json:"agent_id"`
	Runs       int       `json:"runs"`
	LastActive time.Time `json:"last_active"`
}

type RoleSource struct {
	ID       string
	Version  string
	Revision string
}

type RoleDefinition struct {
	StableID     string
	Name         string
	Instructions string
	Checksum     string
}

type RoleSyncResult struct {
	Added       int      `json:"added"`
	Updated     int      `json:"updated"`
	Unchanged   int      `json:"unchanged"`
	Removed     int      `json:"removed"`
	Deactivated int      `json:"deactivated"`
	Conflicts   []string `json:"conflicts"`
}
