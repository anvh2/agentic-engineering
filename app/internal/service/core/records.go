package core

import "github.com/anvh2/agentic-engineering/app/internal/models/coordination"

type (
	Principal         = coordination.Principal
	Message           = coordination.Message
	MessagePage       = coordination.MessagePage
	Participant       = coordination.Participant
	ObjectiveView     = coordination.ObjectiveView
	TaskStatus        = coordination.TaskStatus
	Task              = coordination.Task
	Project           = coordination.Project
	ParticipantRecord = coordination.ParticipantRecord
	Duty              = coordination.Duty
	Verdict           = coordination.Verdict
	Review            = coordination.Review
	TurnUsageSummary  = coordination.TurnUsageSummary
	TurnSummary       = coordination.TurnSummary
	SpendTotals       = coordination.SpendTotals
)

const (
	TaskOpen                = coordination.TaskOpen
	TaskInProgress          = coordination.TaskInProgress
	TaskBlocked             = coordination.TaskBlocked
	TaskSubmitted           = coordination.TaskSubmitted
	TaskAccepted            = coordination.TaskAccepted
	TaskRejected            = coordination.TaskRejected
	DutyAssignee            = coordination.DutyAssignee
	DutyReviewer            = coordination.DutyReviewer
	VerdictApproved         = coordination.VerdictApproved
	VerdictChangesRequested = coordination.VerdictChangesRequested
)
