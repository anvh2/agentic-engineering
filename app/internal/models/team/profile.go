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
	Effort         string   `json:"effort,omitempty"`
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

// Budget enforcement modes. WARN is the default and the only behaviour a
// database from before the setting existed ever had.
const (
	BudgetEnforcementWarn = "WARN"
	BudgetEnforcementHard = "HARD"
)

// Native harness profiles. NATIVE is the default and leaves the harness as the
// user configured it, which is what a native baseline measures.
const (
	NativeProfileNative = "NATIVE"
	NativeProfileLean   = "LEAN"
)

// Knowledge loading modes for a new native session.
const (
	// KnowledgeManifestFirst injects Engineering DNA, the role and approved
	// binding rules, and advertises every other document from the manifest to be
	// read on demand. It is the default.
	KnowledgeManifestFirst = "MANIFEST_FIRST"
	// KnowledgeFullBootstrap injects every bootstrap document that fits the 24 KB
	// budget, the behaviour before manifest-first loading existed.
	KnowledgeFullBootstrap = "FULL_BOOTSTRAP"
)

// Persistent session modes.
const (
	PersistentSessionsOff = "OFF"
	PersistentSessionsOn  = "ON"
)

// DesktopSettings is the Director's budget: the estimated cost one issue may
// reach, in minor units of Currency. Zero means no budget. It is compared with
// harness-reported estimates. Under WARN the Director is told and nothing
// stops; under HARD the runtime refuses to start the next turn once the
// reported estimate reaches the budget. An empty enforcement means WARN.
type DesktopSettings struct {
	BudgetCents       int64  `json:"budgetCents"`
	Currency          string `json:"currency"`
	BudgetEnforcement string `json:"budgetEnforcement"`
	// NativeProfile selects how much of the harness's own configuration an
	// unattended turn keeps. Empty means NATIVE.
	NativeProfile string `json:"nativeProfile"`
	// KnowledgeLoading selects how much knowledge a new native session is given
	// up front. Empty means MANIFEST_FIRST.
	KnowledgeLoading string `json:"knowledgeLoading"`
	// PersistentSessions lets a supported native process outlive its turn. Empty means OFF.
	PersistentSessions string `json:"persistentSessions"`
}

// Loading returns the effective knowledge loading mode.
func (s DesktopSettings) Loading() string {
	if s.KnowledgeLoading == KnowledgeFullBootstrap {
		return KnowledgeFullBootstrap
	}
	return KnowledgeManifestFirst
}

// Persistent returns the effective persistent-session mode.
func (s DesktopSettings) Persistent() string {
	if s.PersistentSessions == PersistentSessionsOn {
		return PersistentSessionsOn
	}
	return PersistentSessionsOff
}

// Defaults returns the settings of an installation that has saved nothing.
func DefaultDesktopSettings() DesktopSettings {
	return DesktopSettings{
		Currency: CurrencyUSD, BudgetEnforcement: BudgetEnforcementWarn, NativeProfile: NativeProfileNative,
		KnowledgeLoading: KnowledgeManifestFirst, PersistentSessions: PersistentSessionsOff,
	}
}

// Profile returns the effective native profile, treating an unset value as NATIVE.
func (s DesktopSettings) Profile() string {
	if s.NativeProfile == NativeProfileLean {
		return NativeProfileLean
	}
	return NativeProfileNative
}

// Enforcement returns the effective mode, treating an unset value as WARN.
func (s DesktopSettings) Enforcement() string {
	if s.BudgetEnforcement == BudgetEnforcementHard {
		return BudgetEnforcementHard
	}
	return BudgetEnforcementWarn
}

// AgentActivity summarizes the native runs recorded for one Team agent.
type AgentActivity struct {
	AgentID string `json:"agentId"`
	Runs    int    `json:"runs"`
	// LastActive is when the latest run ended, or started while it still runs.
	LastActive string `json:"lastActive"`
}
