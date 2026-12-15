package store

import (
	"errors"
	"fmt"
)

var (
	ErrMissing         = errors.New("record does not exist")
	ErrStale           = errors.New("write did not match the current record")
	ErrTurnRunning     = errors.New("a turn is already running")
	ErrUsernameTaken   = fmt.Errorf("the username belongs to another agent: %w", ErrStale)
	ErrAgentBusy       = errors.New("the agent is part of a running execution")
	ErrAgentReferenced = errors.New("the agent has work on record")
	ErrRoleNameTaken   = errors.New("another role already has this name in a different letter case")
)
