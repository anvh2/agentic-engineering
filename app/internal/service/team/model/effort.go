package team

import (
	"errors"
	"slices"
)

const (
	HarnessClaude = "CLAUDE"
	HarnessCodex  = "CODEX"
)

const MaxEffortLength = 32

var claudeEfforts = []string{"low", "medium", "high"}

var (
	errClaudeEffort  = errors.New("unsupported Claude reasoning effort: use low, medium, high or leave it empty for the native default")
	errCodexEffort   = errors.New("unsupported Codex reasoning effort: use a lowercase effort the model advertises (for example low, medium, high, xhigh) or leave it empty for the native default")
	errEffortHarness = errors.New("reasoning effort requires the Claude or Codex harness")
)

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
