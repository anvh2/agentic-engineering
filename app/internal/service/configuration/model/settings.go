package configuration

type DesktopSettings struct {
	BudgetCents       int64             `json:"budgetCents"`
	Currency          string            `json:"currency"`
	BudgetEnforcement BudgetEnforcement `json:"budgetEnforcement"`
	NativeProfile     NativeProfile     `json:"nativeProfile"`
	KnowledgeLoading  KnowledgeLoading  `json:"knowledgeLoading"`
}

const (
	CurrencyUSD    = "USD"
	MaxBudgetCents = 100_000_000_00
)

type BudgetEnforcement string

const (
	BudgetEnforcementWarn BudgetEnforcement = "WARN"
	BudgetEnforcementHard BudgetEnforcement = "HARD"
)

type NativeProfile string

const (
	NativeProfileNative NativeProfile = "NATIVE"
	NativeProfileLean   NativeProfile = "LEAN"
)

type KnowledgeLoading string

const (
	KnowledgeManifestFirst KnowledgeLoading = "MANIFEST_FIRST"
	KnowledgeFullBootstrap KnowledgeLoading = "FULL_BOOTSTRAP"
)

func (s DesktopSettings) Loading() KnowledgeLoading {
	if s.KnowledgeLoading == KnowledgeFullBootstrap {
		return KnowledgeFullBootstrap
	}
	return KnowledgeManifestFirst
}

func DefaultDesktopSettings() DesktopSettings {
	return DesktopSettings{
		Currency:          CurrencyUSD,
		BudgetEnforcement: BudgetEnforcementWarn,
		NativeProfile:     NativeProfileNative,
		KnowledgeLoading:  KnowledgeManifestFirst,
	}
}

func (s DesktopSettings) Profile() NativeProfile {
	if s.NativeProfile == NativeProfileLean {
		return NativeProfileLean
	}
	return NativeProfileNative
}

func (s DesktopSettings) Enforcement() BudgetEnforcement {
	if s.BudgetEnforcement == BudgetEnforcementHard {
		return BudgetEnforcementHard
	}
	return BudgetEnforcementWarn
}
