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

const (
	// CurrencyUSD is the only supported budget currency; harness cost
	// estimates are reported in it.
	CurrencyUSD = "USD"
	// MaxBudgetCents keeps the value exact in the JavaScript frontend.
	MaxBudgetCents = 100_000_000_00
)

// DesktopSettings is the Director's budget: the estimated cost one issue may
// reach, in minor units of Currency. Zero means no budget. It is compared with
// harness-reported estimates to warn the Director and never stops a run.
type DesktopSettings struct {
	BudgetCents int64  `json:"budgetCents"`
	Currency    string `json:"currency"`
}
