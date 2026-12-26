package store

import (
	"errors"
	"fmt"
	"strings"
)

var (
	ErrMissing         = errors.New("record does not exist")
	ErrStale           = errors.New("write did not match the current record")
	ErrTurnRunning     = errors.New("a turn is already running")
	ErrUsernameTaken   = fmt.Errorf("the username belongs to another agent: %w", ErrStale)
	ErrAgentBusy       = errors.New("the agent is part of a running execution")
	ErrAgentReferenced = errors.New("the agent has work on record")
	ErrRoleNameTaken   = errors.New("another role already has this name in a different letter case")
	// ErrScopeRepository reports an issue scope that names a repository the
	// issue's project does not link.
	ErrScopeRepository = errors.New("the issue scope names a repository the project does not link")
	// ErrRevisionPending reports a plan whose latest revision awaits the
	// Owner's approval, so no new issue may be created from it yet.
	ErrRevisionPending = errors.New("the latest revision of the plan awaits approval")
)

// PlanHomeError reports that removing a conversation would leave unfinished
// plans without their home conversation. Plans names them by key.
type PlanHomeError struct {
	Plans []string
}

func (e PlanHomeError) Error() string {
	return fmt.Sprintf("the conversation is the home of the unfinished %s", strings.Join(e.Plans, ", "))
}

// HomeRefusedError reports why a conversation or agent cannot be a plan's
// home. Reason is safe to show the Owner.
type HomeRefusedError struct {
	Reason string
}

func (e HomeRefusedError) Error() string {
	return "the plan cannot move there: " + e.Reason
}

// RepositoryInUseError reports that a project save would unlink a repository
// that an unfinished execution still works in. Issues names those issues by
// key, so the caller can say which work to finish or cancel first.
type RepositoryInUseError struct {
	Issues []string
}

func (e RepositoryInUseError) Error() string {
	return fmt.Sprintf("a repository being unlinked is used by the unfinished execution of %s", strings.Join(e.Issues, ", "))
}
