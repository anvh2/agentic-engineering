package agent

import (
	"encoding/json"
	"strings"
)

// Model checks. They describe how well the model a native harness actually
// reported agrees with the one the runtime asked for.
const (
	// ModelMatch: the harness reported a model that agrees with the request.
	ModelMatch = "MATCH"
	// ModelMismatch: the harness reported a different model than requested.
	ModelMismatch = "MISMATCH"
	// ModelDefault: nothing was requested, so the harness default applied and
	// there is nothing to compare; the reported model is still recorded.
	ModelDefault = "DEFAULT"
	// ModelUnavailable: the harness reported no model on its stream (Codex's
	// exec stream names none), so what ran is unknown rather than assumed.
	ModelUnavailable = "UNAVAILABLE"
)

// ObservedModel returns the model a native stream states it is running. Only
// Claude's init event carries one; every other event, and Codex, return false.
func ObservedModel(event Event) (string, bool) {
	if event.Type != "system" {
		return "", false
	}
	var init struct {
		Subtype string `json:"subtype"`
		Model   string `json:"model"`
	}
	if json.Unmarshal(event.Raw, &init) != nil || init.Subtype != "init" || init.Model == "" {
		return "", false
	}
	return init.Model, true
}

// CheckModel compares a requested model with the observed one. A requested
// alias such as "haiku" or a short name such as "claude-haiku-4-5" agrees with
// the full dated identifier the harness reports, so agreement is containment in
// either direction. An observed model with nothing requested is DEFAULT.
func CheckModel(requested, observed string) string {
	requested, observed = strings.ToLower(strings.TrimSpace(requested)), strings.ToLower(strings.TrimSpace(observed))
	switch {
	case observed == "":
		return ModelUnavailable
	case requested == "":
		return ModelDefault
	case strings.Contains(observed, requested) || strings.Contains(requested, observed):
		return ModelMatch
	}
	return ModelMismatch
}
