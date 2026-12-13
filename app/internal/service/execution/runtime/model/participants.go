package runtime

type Duty string

const (
	DutyAssignee Duty = "ASSIGNEE"
	DutyReviewer Duty = "REVIEWER"
)

const (
	UsernameHuman  = "human"
	UsernameSystem = "system"
)
