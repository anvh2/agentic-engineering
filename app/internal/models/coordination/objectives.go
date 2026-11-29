package coordination

// Project is the business boundary.
type Project struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Objective is the record created for a collaboration assignment.
type Objective struct {
	ID                 string
	ProjectID          string
	Title              string
	Description        string
	AcceptanceCriteria string
	WakeBudget         int
}
