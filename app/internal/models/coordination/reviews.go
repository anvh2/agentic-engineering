package coordination

// Duty is the Director's assignment of a participant on an objective.
type Duty string

const (
	DutyAssignee Duty = "assignee"
	DutyReviewer Duty = "reviewer"
)

// Verdict is an independent reviewer's conclusion about submitted work.
type Verdict string

const (
	VerdictApproved         Verdict = "approved"
	VerdictChangesRequested Verdict = "changes_requested"
)

// Review is one recorded verdict.
type Review struct {
	ID           string  `json:"id"`
	ObjectiveID  string  `json:"objective_id"`
	Reviewer     string  `json:"reviewer"` // participant handle
	TurnID       string  `json:"turn_id"`
	Verdict      Verdict `json:"verdict"`
	Summary      string  `json:"summary"`
	Verification string  `json:"verification"`
	CreatedAt    string  `json:"created_at"`
}
