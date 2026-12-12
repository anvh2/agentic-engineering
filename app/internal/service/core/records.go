package core

import "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

type (
	Principal         = coordination.Principal
	Message           = coordination.Message
	MessagePage       = coordination.MessagePage
	Participant       = coordination.Participant
	ObjectiveView     = coordination.ObjectiveView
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
	DutyAssignee            = coordination.DutyAssignee
	DutyReviewer            = coordination.DutyReviewer
	VerdictApproved         = coordination.VerdictApproved
	VerdictChangesRequested = coordination.VerdictChangesRequested
)
