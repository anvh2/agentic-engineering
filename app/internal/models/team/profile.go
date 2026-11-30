package team

// Profile is the current configuration of a Team agent. Its public ID stays
// constant when its username, native harness or engineering role changes.
type Profile struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Username       string   `json:"username"`
	Role           string   `json:"role"`
	Harness        string   `json:"harness"`
	Model          string   `json:"model"`
	KnowledgeRoot  string   `json:"knowledgeRoot"`
	Languages      []string `json:"languages"`
	Assigned       []string `json:"assigned"`
	AssignedGroups []string `json:"assignedGroups"`
}

// DesktopSettings holds persisted desktop preferences for Approval and Budget.
// BudgetCents is the canonical monetary representation in USD minor units (cents).
// These are persisted preferences and estimates, distinct from actual usage and enforcement.
type DesktopSettings struct {
	Approval    bool    `json:"approval"`
	BudgetCents int64   `json:"budgetCents"`
	BudgetUSD   float64 `json:"budget"`
	Currency    string  `json:"currency"`
}
