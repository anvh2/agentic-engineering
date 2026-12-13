package delivery

import (
	"errors"
	"fmt"
	"slices"
)

var ErrTransition = errors.New("delivery status transition is not allowed")

type RepositoryStatus string

const (
	Pending    RepositoryStatus = "PENDING"
	Preparing  RepositoryStatus = "PREPARING"
	Committing RepositoryStatus = "COMMITTING"
	Pushing    RepositoryStatus = "PUSHING"
	Completed  RepositoryStatus = "COMPLETED"
	Blocked    RepositoryStatus = "BLOCKED"
	Failed     RepositoryStatus = "FAILED"
)

var repositoryTransitions = map[RepositoryStatus][]RepositoryStatus{
	Pending:    {Preparing, Committing, Completed, Blocked, Failed},
	Preparing:  {Completed, Blocked, Failed},
	Committing: {Completed, Pushing, Blocked, Failed},
	Pushing:    {Completed, Blocked, Failed},
	Blocked:    {Pending, Failed},
	Failed:     {Pending},
	Completed:  {},
}

func (s RepositoryStatus) Valid() bool {
	_, ok := repositoryTransitions[s]
	return ok
}

func (s RepositoryStatus) Allows(next RepositoryStatus) bool {
	return s == next || slices.Contains(repositoryTransitions[s], next)
}

func (s RepositoryStatus) Transit(next RepositoryStatus) (RepositoryStatus, error) {
	if !s.Allows(next) {
		return s, fmt.Errorf("%w: %s to %s", ErrTransition, s, next)
	}
	return next, nil
}

func (s RepositoryStatus) Terminal() bool { return s == Completed }

func (s RepositoryStatus) InFlight() bool {
	switch s {
	case Preparing, Committing, Pushing:
		return true
	default:
		return false
	}
}

type GroupStatus string

const (
	Planned        GroupStatus = "PLANNED"
	GroupPending   GroupStatus = "PENDING"
	Running        GroupStatus = "RUNNING"
	PartialSuccess GroupStatus = "PARTIAL_SUCCESS"
	GroupBlocked   GroupStatus = "BLOCKED"
	GroupFailed    GroupStatus = "FAILED"
	GroupCompleted GroupStatus = "COMPLETED"
)

func (s GroupStatus) Valid() bool {
	return slices.Contains([]GroupStatus{Planned, GroupPending, Running, PartialSuccess, GroupBlocked, GroupFailed, GroupCompleted}, s)
}

func DeriveGroup(repositories []RepositoryStatus) GroupStatus {
	var completed, failed, blocked, pending int
	for _, status := range repositories {
		switch {
		case status == Completed:
			completed++
		case status == Failed:
			failed++
		case status == Blocked:
			blocked++
		case status == Pending:
			pending++
		case status.InFlight():
			return Running
		}
	}
	switch {
	case completed == len(repositories):
		return GroupCompleted
	case failed+blocked > 0 && completed > 0:
		return PartialSuccess
	case failed > 0:
		return GroupFailed
	case blocked > 0:
		return GroupBlocked
	case completed > 0 && pending > 0:
		return Running
	default:
		return GroupPending
	}
}

type RecoveryClass string

const (
	RecoveryNone           RecoveryClass = "NONE"
	RecoveryRetryable      RecoveryClass = "RETRYABLE"
	RecoveryReviewRequired RecoveryClass = "REVIEW_REQUIRED"
)

func (c RecoveryClass) Valid() bool {
	return slices.Contains([]RecoveryClass{RecoveryNone, RecoveryRetryable, RecoveryReviewRequired}, c)
}
