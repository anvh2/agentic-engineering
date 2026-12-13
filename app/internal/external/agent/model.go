package agent

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

const (
	ModelMatch       = "MATCH"
	ModelMismatch    = "MISMATCH"
	ModelDefault     = "DEFAULT"
	ModelUnavailable = "UNAVAILABLE"
)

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
	system := DecodeEvent(event).system
	if system == nil || system.Subtype != "init" || system.Model == "" {
		return "", false
	}
	return system.Model, true
}

const ModelFamilyMatch = "FAMILY_MATCH"

const ModelUnresolved = "UNRESOLVED"

var modelFamilies = map[string]bool{"haiku": true, "sonnet": true, "opus": true, "fable": true}

type ModelIdentity struct {
	Family string
	Major  int
	Minor  int
	Date   string
}

var (
	modernModel = regexp.MustCompile(`^claude-([a-z]+)-(\d+)(?:-(\d{1,2}))?(?:-(\d{8}))?$`)
	legacyModel = regexp.MustCompile(`^claude-(\d+)(?:-(\d{1,2}))?-([a-z]+)(?:-(\d{8}))?$`)
)

func NormalizeModel(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	if i := strings.Index(name, "["); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	return strings.TrimPrefix(name, "anthropic/")
}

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

func ObservedEffort(event Event) (string, bool) {
	if event.Type != "effort.observed" {
		return "", false
	}
	var observed struct {
		Effort string `json:"effort"`
	}
	if json.Unmarshal(event.Raw, &observed) != nil || !team.EffortIdentifier(observed.Effort) {
		return "", false
	}
	return observed.Effort, true
}

func CheckEffort(requested, observed string) string {
	if observed == "" {
		return ModelUnavailable
	}
	if requested == "" {
		return ModelDefault
	}
	if requested == observed {
		return ModelMatch
	}
	return ModelMismatch
}

const compactionEvent = "context.compacted"

type Compaction struct {
	Trigger   string
	PreTokens *int64
}

func ObservedCompaction(event Event) (Compaction, bool) {
	if event.Type == compactionEvent {
		var c struct {
			Trigger string `json:"trigger"`
		}
		if json.Unmarshal(event.Raw, &c) != nil || c.Trigger == "" {
			return Compaction{}, false
		}
		return Compaction{Trigger: c.Trigger}, true
	}
	if event.Type != "system" {
		return Compaction{}, false
	}
	system := DecodeEvent(event).system
	if system == nil || system.Subtype != "compact_boundary" {
		return Compaction{}, false
	}
	trigger := system.Metadata.Trigger
	if trigger != "manual" && trigger != "auto" {
		trigger = "unknown"
	}
	if system.Metadata.PreTokens != nil && *system.Metadata.PreTokens < 0 {
		system.Metadata.PreTokens = nil
	}
	return Compaction{Trigger: trigger, PreTokens: system.Metadata.PreTokens}, true
}
