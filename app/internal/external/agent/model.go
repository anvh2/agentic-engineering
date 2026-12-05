package agent

import (
	"encoding/json"
	"regexp"
	"strconv"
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

// ObservedModel returns the model a native stream or app-server response
// states it is running. Codex exec streams do not expose this identity.
func ObservedModel(event Event) (string, bool) {
	if event.Type == "model.observed" {
		var observed struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(event.Raw, &observed) == nil && observed.Model != "" {
			return observed.Model, true
		}
		return "", false
	}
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

// ModelFamilyMatch: the request named only a family ("haiku") or a version
// without a date. The harness resolves that to a concrete release the runtime
// cannot predict, so agreement on the family is all that can be confirmed.
const ModelFamilyMatch = "FAMILY_MATCH"

// ModelUnresolved: the requested name is neither a known alias nor a
// recognizable model identifier, so it cannot be compared with what ran. This is
// not a mismatch: nothing says the harness ignored the request.
const ModelUnresolved = "UNRESOLVED"

// modelFamilies are the aliases a harness accepts for "the latest model of this
// family". An alias names a family only; it never pins a version.
var modelFamilies = map[string]bool{"haiku": true, "sonnet": true, "opus": true, "fable": true}

// ModelIdentity is a parsed model name. Version fields are -1 and Date is empty
// when the name does not carry them.
type ModelIdentity struct {
	Family string
	Major  int
	Minor  int
	Date   string
}

var (
	// claude-<family>-<major>[-<minor>][-<date>], e.g. claude-haiku-4-5-20251001.
	modernModel = regexp.MustCompile(`^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-(\d{8}))?$`)
	// claude-<major>[-<minor>]-<family>[-<date>], e.g. claude-3-5-haiku-20241022.
	legacyModel = regexp.MustCompile(`^claude-(\d+)(?:-(\d{1,2}))?-([a-z]+)(?:-(\d{8}))?$`)
)

// NormalizeModel lowercases a model name and removes the context-window suffix
// ("[1m]") and provider prefix some harnesses add. It does not guess anything
// else.
func NormalizeModel(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if i := strings.Index(name, "["); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	return strings.TrimPrefix(name, "anthropic/")
}

// ParseModel resolves a normalized name to a family and version. ok is false for
// an alias (family only, version unknown is reported by IsAlias), an unknown
// format, or anything else that is not a concrete identifier.
func ParseModel(name string) (ModelIdentity, bool) {
	name = NormalizeModel(name)
	if m := modernModel.FindStringSubmatch(name); m != nil {
		return identity(m[1], m[2], m[3], m[4]), true
	}
	if m := legacyModel.FindStringSubmatch(name); m != nil {
		return identity(m[3], m[1], m[2], m[4]), true
	}
	return ModelIdentity{}, false
}

func identity(family, major, minor, date string) ModelIdentity {
	id := ModelIdentity{Family: family, Major: atoi(major), Minor: -1, Date: date}
	if minor != "" {
		id.Minor = atoi(minor)
	}
	return id
}

func atoi(text string) int {
	n, err := strconv.Atoi(text)
	if err != nil {
		return -1
	}
	return n
}

// IsAlias reports whether name is a bare family alias such as "haiku".
func IsAlias(name string) bool { return modelFamilies[NormalizeModel(name)] }

// CheckModel compares a requested model with the one the harness reported.
//
//   - An exact identifier agrees only when family and version agree, and the date
//     too when the request carries one. A missing minor version means ".0".
//   - A bare family alias agrees when the family is the same and is reported as
//     FAMILY_MATCH: which release the alias resolved to is not the runtime's to
//     know.
//   - A name in an unknown format agrees only by exact equality; otherwise it is
//     UNRESOLVED, never a guessed match or mismatch.
//
// Substring containment is deliberately not used: "claude-haiku-4" must not
// match "claude-haiku-4-5", and "opus" must not match a model that merely
// mentions it.
func CheckModel(requested, observed string) string {
	requested, observed = NormalizeModel(requested), NormalizeModel(observed)
	switch {
	case observed == "":
		return ModelUnavailable
	case requested == "":
		return ModelDefault
	case requested == observed:
		return ModelMatch
	}
	seen, seenOK := ParseModel(observed)
	if modelFamilies[requested] {
		switch {
		case !seenOK:
			return ModelUnresolved
		case seen.Family == requested:
			return ModelFamilyMatch
		}
		return ModelMismatch
	}
	asked, askedOK := ParseModel(requested)
	if !askedOK || !seenOK {
		return ModelUnresolved
	}
	switch {
	case asked.Family != seen.Family, asked.Major != seen.Major, max(asked.Minor, 0) != max(seen.Minor, 0):
		return ModelMismatch
	case asked.Date != "" && asked.Date != seen.Date:
		return ModelMismatch
	case asked.Date == "":
		return ModelFamilyMatch
	}
	return ModelMatch
}
