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
	// ErrRevisionPending reports an objective with a material change that
	// awaits the Owner's approval, so no new issue may be planned yet.
	ErrRevisionPending = errors.New("a material change of the objective awaits approval")
	// ErrPlanMissing reports the approval of an objective without a plan.
	ErrPlanMissing = errors.New("the objective has no plan")
	// ErrPlanExists reports a second plan for one objective.
	ErrPlanExists = errors.New("the objective already has a plan")
	// ErrObjectiveOwned reports a change that a document or issue cannot make
	// on its own while it belongs to an objective.
	ErrObjectiveOwned = errors.New("the record belongs to an objective")
)

// PrimaryConversationError reports that removing a conversation would leave
// unfinished objectives without theirs. Objectives names them by key.
type PrimaryConversationError struct {
	Objectives []string
}

func (e PrimaryConversationError) Error() string {
	return fmt.Sprintf("the conversation is the primary one of the unfinished %s", strings.Join(e.Objectives, ", "))
}

// ConversationRefusedError reports why a conversation or agent cannot be an
// objective's primary conversation. Reason is safe to show the Owner.
type ConversationRefusedError struct {
	Reason string
}

func (e ConversationRefusedError) Error() string {
	return "the objective cannot move there: " + e.Reason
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
