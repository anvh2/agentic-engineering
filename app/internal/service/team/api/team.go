package team

import (
	"errors"
)

type Profile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Username       string   `json:"username"`
	Role           string   `json:"role"`
	Harness        string   `json:"harness"`
	Model          string   `json:"model"`
	Effort         string   `json:"effort,omitempty"`
	KnowledgeRoot  string   `json:"knowledgeRoot"`
	Languages      []string `json:"languages"`
	Assigned       []string `json:"assigned"`
	AssignedGroups []string `json:"assignedGroups"`
}

type AgentActivity struct {
	AgentID    string `json:"agentId"`
	Runs       int    `json:"runs"`
	LastActive string `json:"lastActive"`
}

var ErrRoleReadOnly = errors.New("role is imported from a knowledge source and is read-only")

var ErrRoleNameTaken = errors.New("another role already has this name in a different letter case")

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
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Removed   int      `json:"removed"`
	Retired   int      `json:"retired"`
	Conflicts []string `json:"conflicts"`
}
