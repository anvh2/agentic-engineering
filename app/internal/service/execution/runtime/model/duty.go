package coordination

// Duty is the Director's assignment of a participant on an objective.
type Duty string

const (
	DutyAssignee Duty = "ASSIGNEE"
	DutyReviewer Duty = "REVIEWER"
)
