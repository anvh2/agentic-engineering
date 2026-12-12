package team

import "errors"

// Role origins.
const (
	RoleCustom   = "CUSTOM"
	RoleImported = "IMPORTED"
)

// ErrRoleReadOnly reports an attempt to edit a role owned by a knowledge source.
var ErrRoleReadOnly = errors.New("role is imported from a knowledge source and is read-only")

// RoleSource identifies the knowledge pack a set of roles came from.
type RoleSource struct {
	ID       string
	Version  string
	Revision string
}

// RoleDefinition is one role read from a manifest entry.
type RoleDefinition struct {
	StableID     string
	Name         string
	Instructions string
	Checksum     string
}

// RoleRecord is a stored role with its source identity.
type RoleRecord struct {
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
	Origin       string `json:"origin"`
	SourceID     string `json:"sourceId"`
	StableID     string `json:"stableId"`
	Version      string `json:"version"`
	Revision     string `json:"revision"`
	Checksum     string `json:"checksum"`
	Retired      bool   `json:"retired"`
}

// RoleSyncResult counts what one sync changed. Conflicts names pack roles that
// were skipped because a custom role already uses the name.
type RoleSyncResult struct {
	Added     int      `json:"added"`
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Removed   int      `json:"removed"`
	Retired   int      `json:"retired"`
	Conflicts []string `json:"conflicts"`
}
