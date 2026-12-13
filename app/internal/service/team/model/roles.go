package team

import "errors"

// Role origins.
const (
	RoleCustom   = "CUSTOM"
	RoleImported = "IMPORTED"
)

// ErrRoleReadOnly reports an attempt to edit a role owned by a knowledge source.
var ErrRoleReadOnly = errors.New("role is imported from a knowledge source and is read-only")

// ErrRoleNameTaken reports a role name that another role already uses in a
// different letter case: Developer and developer are one role.
var ErrRoleNameTaken = errors.New("another role already has this name in a different letter case")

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
