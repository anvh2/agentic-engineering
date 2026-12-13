package runtime

// Duty is the Director's assignment of a participant on an objective.
type Duty string

const (
	DutyAssignee Duty = "ASSIGNEE"
	DutyReviewer Duty = "REVIEWER"
)

// Reserved handles that are never participants.
const (
	UsernameHuman  = "human"
	UsernameSystem = "system"
)
