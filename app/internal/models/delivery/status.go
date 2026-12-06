package delivery

import (
	"errors"
	"fmt"
	"slices"
)

// ErrTransition means a status write is not in the declared transition table.
var ErrTransition = errors.New("delivery status transition is not allowed")

// RepositoryStatus is the lifecycle of one repository delivery.
type RepositoryStatus string

const (
	// Pending has not started, or waits for an upstream gate.
	Pending RepositoryStatus = "PENDING"
	// Preparing exports the patch.
	Preparing RepositoryStatus = "PREPARING"
	// Committing creates the delivery commit.
	Committing RepositoryStatus = "COMMITTING"
	// Pushing publishes the delivery branch.
	Pushing RepositoryStatus = "PUSHING"
	// PROpen has an open draft pull request that was not verified yet.
	PROpen RepositoryStatus = "PR_OPEN"
	// Verifying reads CI, approvals and branch protection for the exact head.
	Verifying RepositoryStatus = "VERIFYING"
	// ReadyToMerge passed every gate and waits for merge authorization.
	ReadyToMerge RepositoryStatus = "READY_TO_MERGE"
	// Merging runs the authorized merge.
	Merging RepositoryStatus = "MERGING"
	// Completed satisfied the delivery policy for this repository.
	Completed RepositoryStatus = "COMPLETED"
	// Blocked cannot proceed until a recorded blocker is resolved.
	Blocked RepositoryStatus = "BLOCKED"
	// Failed stopped on an operation failure.
	Failed RepositoryStatus = "FAILED"
)

// repositoryTransitions is the only way a repository delivery changes status
// (ARC-07). Failed and Blocked return through Pending when a retry is accepted;
// the operation ledger then resumes at the first unfinished operation.
var repositoryTransitions = map[RepositoryStatus][]RepositoryStatus{
	Pending:      {Preparing, Committing, Completed, Blocked, Failed},
	Preparing:    {Completed, Blocked, Failed},
	Committing:   {Completed, Pushing, Blocked, Failed},
	Pushing:      {PROpen, Blocked, Failed},
	PROpen:       {Verifying, Blocked, Failed, Completed},
	Verifying:    {PROpen, ReadyToMerge, Blocked, Failed, Completed},
	ReadyToMerge: {Verifying, Merging, Blocked, Failed, Completed},
	Merging:      {Completed, Verifying, Blocked, Failed},
	Blocked:      {Pending, Failed},
	Failed:       {Pending},
	Completed:    {},
}

// Valid reports whether the status is declared.
func (s RepositoryStatus) Valid() bool {
	_, ok := repositoryTransitions[s]
	return ok
}

// Allows reports whether a write from s to next is declared. Staying in the
// same status is a no-op, not a transition.
func (s RepositoryStatus) Allows(next RepositoryStatus) bool {
	return s == next || slices.Contains(repositoryTransitions[s], next)
}

// Transit returns next when the transition is declared.
func (s RepositoryStatus) Transit(next RepositoryStatus) (RepositoryStatus, error) {
	if !s.Allows(next) {
		return s, fmt.Errorf("%w: %s to %s", ErrTransition, s, next)
	}
	return next, nil
}

// Terminal reports whether nothing more happens to the repository.
func (s RepositoryStatus) Terminal() bool { return s == Completed }

// InFlight reports whether the runtime or the remote is still working on it.
func (s RepositoryStatus) InFlight() bool {
	switch s {
	case Preparing, Committing, Pushing, PROpen, Verifying, ReadyToMerge, Merging:
		return true
	default:
		return false
	}
}

// GroupStatus is the lifecycle of one attempt's delivery group.
type GroupStatus string

const (
	// Planned is stored before acceptance and carries nothing yet.
	Planned GroupStatus = "PLANNED"
	// GroupPending was accepted and no repository started.
	GroupPending GroupStatus = "PENDING"
	// Running has repositories in flight or between stages.
	Running GroupStatus = "RUNNING"
	// PartialSuccess has completed repositories and others that failed or are blocked.
	PartialSuccess GroupStatus = "PARTIAL_SUCCESS"
	// GroupBlocked has blocked repositories and none completed or failed.
	GroupBlocked GroupStatus = "BLOCKED"
	// GroupFailed has failed repositories and none completed.
	GroupFailed GroupStatus = "FAILED"
	// GroupCompleted satisfied the policy for every repository.
	GroupCompleted GroupStatus = "COMPLETED"
)

// Valid reports whether the status is declared.
func (s GroupStatus) Valid() bool {
	return slices.Contains([]GroupStatus{Planned, GroupPending, Running, PartialSuccess, GroupBlocked, GroupFailed, GroupCompleted}, s)
}

// DeriveGroup is the group status implied by its repositories. It is the only
// way a group status is computed, so a group never contradicts its members.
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

// RecoveryClass tells the Director what a failed or blocked repository needs.
type RecoveryClass string

const (
	// RecoveryNone has nothing to recover.
	RecoveryNone RecoveryClass = "NONE"
	// RecoveryRetryable can be retried with the same reviewed content.
	RecoveryRetryable RecoveryClass = "RETRYABLE"
	// RecoveryWaiting resumes by itself when an upstream gate passes.
	RecoveryWaiting RecoveryClass = "WAITING"
	// RecoveryReviewRequired means reviewed content changed: it needs a new
	// review, and a retry could never be safe.
	RecoveryReviewRequired RecoveryClass = "REVIEW_REQUIRED"
)

// Valid reports whether the class is declared.
func (c RecoveryClass) Valid() bool {
	return slices.Contains([]RecoveryClass{RecoveryNone, RecoveryRetryable, RecoveryWaiting, RecoveryReviewRequired}, c)
}
