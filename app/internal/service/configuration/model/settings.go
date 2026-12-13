package configuration

// DesktopSettings is the "desktop" document of the settings table. The budget
// is the estimated cost one issue may reach, in minor units of Currency; zero
// means no budget. It is compared with harness-reported estimates. Under WARN
// the Director is told and nothing stops; under HARD the runtime refuses to
// start the next turn once the reported estimate reaches the budget.
type DesktopSettings struct {
	BudgetCents int64 `json:"budgetCents"`
	// Currency is not stored: every budget is in CurrencyUSD.
	Currency string `json:"currency"`
	// BudgetEnforcement left empty means WARN.
	BudgetEnforcement BudgetEnforcement `json:"budgetEnforcement"`
	// NativeProfile left empty means NATIVE.
	NativeProfile NativeProfile `json:"nativeProfile"`
	// KnowledgeLoading left empty means MANIFEST_FIRST.
	KnowledgeLoading KnowledgeLoading `json:"knowledgeLoading"`
}

const (
	// CurrencyUSD is the only supported budget currency; harness cost
	// estimates are reported in it.
	CurrencyUSD = "USD"
	// MaxBudgetCents keeps the value exact in the JavaScript frontend.
	MaxBudgetCents = 100_000_000_00
)

// BudgetEnforcement is what the runtime does once the budget is passed.
type BudgetEnforcement string

// Budget enforcement modes. WARN is the default and the only behaviour a
// database from before the setting existed ever had.
const (
	BudgetEnforcementWarn BudgetEnforcement = "WARN"
	BudgetEnforcementHard BudgetEnforcement = "HARD"
)

// NativeProfile is how much of the harness's own configuration a turn keeps.
type NativeProfile string

// Native harness profiles. NATIVE is the default and leaves the harness as the
// user configured it, which is what a native baseline measures.
const (
	NativeProfileNative NativeProfile = "NATIVE"
	NativeProfileLean   NativeProfile = "LEAN"
)

// KnowledgeLoading is how much knowledge a new native session is given up front.
type KnowledgeLoading string

// Knowledge loading modes for a new native session.
const (
	// KnowledgeManifestFirst injects Engineering DNA, the role and approved
	// binding rules, and advertises every other document from the manifest to be
	// read on demand. It is the default.
	KnowledgeManifestFirst KnowledgeLoading = "MANIFEST_FIRST"
	// KnowledgeFullBootstrap injects every bootstrap document that fits the 24 KB
	// budget, the behaviour before manifest-first loading existed.
	KnowledgeFullBootstrap KnowledgeLoading = "FULL_BOOTSTRAP"
)

// Loading returns the effective knowledge loading mode.
func (s DesktopSettings) Loading() KnowledgeLoading {
	if s.KnowledgeLoading == KnowledgeFullBootstrap {
		return KnowledgeFullBootstrap
	}
	return KnowledgeManifestFirst
}

// Defaults returns the settings of an installation that has saved nothing.
func DefaultDesktopSettings() DesktopSettings {
	return DesktopSettings{
		Currency:          CurrencyUSD,
		BudgetEnforcement: BudgetEnforcementWarn,
		NativeProfile:     NativeProfileNative,
		KnowledgeLoading:  KnowledgeManifestFirst,
	}
}

// Profile returns the effective native profile, treating an unset value as NATIVE.
func (s DesktopSettings) Profile() NativeProfile {
	if s.NativeProfile == NativeProfileLean {
		return NativeProfileLean
	}
	return NativeProfileNative
}

// Enforcement returns the effective mode, treating an unset value as WARN.
func (s DesktopSettings) Enforcement() BudgetEnforcement {
	if s.BudgetEnforcement == BudgetEnforcementHard {
		return BudgetEnforcementHard
	}
	return BudgetEnforcementWarn
}
