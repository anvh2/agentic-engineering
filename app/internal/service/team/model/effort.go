package team

import (
	"errors"
	"slices"
)

// Native harness names stored in a Team profile.
const (
	HarnessClaude = "Claude"
	HarnessCodex  = "Codex"
)

// MaxEffortLength bounds a stored reasoning effort.
const MaxEffortLength = 32

// claudeEfforts is what the installed Claude Code CLI documents for --effort
// (2.1.59: "low, medium, high"). A newer value is refused until verified.
var claudeEfforts = []string{"low", "medium", "high"}

var (
	errClaudeEffort  = errors.New("unsupported Claude reasoning effort: use low, medium, high or leave it empty for the native default")
	errCodexEffort   = errors.New("unsupported Codex reasoning effort: use a lowercase effort the model advertises (for example low, medium, high, xhigh) or leave it empty for the native default")
	errEffortHarness = errors.New("reasoning effort requires the Claude or Codex harness")
)

// ValidateEffort checks an optional reasoning effort for a harness. Empty keeps
// the harness's native default and is always valid. Codex accepts any non-empty
// effort the selected model advertises (app-server ReasoningEffort is an open
// string), so only its shape is checked here: a lowercase identifier cannot
// change the configuration override it is passed in. Whether the model accepts
// it is reported by Codex itself, never assumed.
func ValidateEffort(harness, effort string) error {
	if effort == "" {
		return nil
	}
	switch harness {
	case HarnessClaude:
		if slices.Contains(claudeEfforts, effort) {
			return nil
		}
		return errClaudeEffort
	case HarnessCodex:
		if EffortIdentifier(effort) {
			return nil
		}
		return errCodexEffort
	default:
		return errEffortHarness
	}
}

// EffortIdentifier reports whether value is a bounded lowercase identifier:
// a letter first, then letters, digits, '_' or '-'.
func EffortIdentifier(value string) bool {
	if value == "" || len(value) > MaxEffortLength {
		return false
	}
	for i, c := range value {
		if c >= 'a' && c <= 'z' || i > 0 && (c >= '0' && c <= '9' || c == '_' || c == '-') {
			continue
		}
		return false
	}
	return true
}
