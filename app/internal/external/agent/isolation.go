package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const (
	LaunchNative = "NATIVE"
	LaunchLean   = "LEAN/2"

	// IsolationStrict is the native configuration of every Claude session
	// Antra starts (owner decision 2026-12-18, ADR-008 amendment). It keeps
	// the native permissions, sandbox, setting sources, project instructions
	// and project MCP servers, and removes what an Antra session neither
	// needs nor can host. Change the version when the set changes, so a
	// session started under another set is not resumed.
	IsolationStrict = "STRICT/1"
)

// strictDisallowedTools are native tools a strict Claude session does not
// get. ScheduleWakeup (the /loop pacer), ListAgents (messaging other local
// sessions) and ReportFindings (a host review panel) serve hosts Antra is
// not. Agent (native subagents) is off because Antra owns orchestration.
// Denying a tool only narrows what the session may do.
var strictDisallowedTools = []string{"Agent", "ListAgents", "ReportFindings", "ScheduleWakeup"}

// ClaudeContext holds the settings that decide what a Claude session loads
// into its context. Each is a documented Claude Code setting applied as
// flag settings for one session; the Owner's settings files are not read
// for them and not changed.
type ClaudeContext struct {
	// AutoMemoryEnabled false stops the session reading or writing the
	// auto-memory directory. Antra's approved knowledge replaces it.
	AutoMemoryEnabled bool `json:"autoMemoryEnabled"`
	// DisableClaudeAiConnectors keeps the account's claude.ai connectors
	// (mail, calendar, documents) out of the session.
	DisableClaudeAiConnectors bool `json:"disableClaudeAiConnectors"`
	// SkillListingMaxDescChars and SkillListingBudgetFraction shorten the
	// skill listing. Every skill stays listed and invocable; only the
	// descriptions are cut to fit the budget.
	SkillListingMaxDescChars   int     `json:"skillListingMaxDescChars"`
	SkillListingBudgetFraction float64 `json:"skillListingBudgetFraction"`
}

func strictClaudeContext() *ClaudeContext {
	return &ClaudeContext{
		DisableClaudeAiConnectors:  true,
		SkillListingMaxDescChars:   120,
		SkillListingBudgetFraction: 0.0001,
	}
}

const maxExcludedSkills = 1024

var (
	ErrLaunchOverrideUnsupported = errors.New("the native harness cannot enforce this launch override")
	ErrInvalidLaunchOverride     = errors.New("invalid launch override")

	launchSkillName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
)

type LaunchPreferences struct {
	ExcludedSkills []string
}

type LaunchConfig struct {
	Kind           Kind     `json:"kind"`
	Profile        string   `json:"profile"`
	ExcludedSkills []string `json:"excludedSkills,omitempty"`
	Isolation      string   `json:"isolation,omitempty"`
}

func ResolveLaunch(kind Kind, lean bool, preferences LaunchPreferences) (LaunchConfig, error) {
	config := LaunchConfig{Kind: kind, Profile: LaunchProfileFor(lean)}
	if kind == Claude {
		config.Isolation = IsolationStrict
	}
	if len(preferences.ExcludedSkills) > maxExcludedSkills {
		return LaunchConfig{}, fmt.Errorf("%w: more than %d excluded skills", ErrInvalidLaunchOverride, maxExcludedSkills)
	}
	for _, name := range preferences.ExcludedSkills {
		if !launchSkillName.MatchString(name) {
			return LaunchConfig{}, fmt.Errorf("%w: skill name %q", ErrInvalidLaunchOverride, name)
		}
	}
	if len(preferences.ExcludedSkills) > 0 {
		config.ExcludedSkills = slices.Compact(slices.Sorted(slices.Values(preferences.ExcludedSkills)))
		if kind != Claude {
			return LaunchConfig{}, fmt.Errorf("%w: %s skill exclusions", ErrLaunchOverrideUnsupported, kind.Label())
		}
	}
	return config, nil
}

func LaunchProfileFor(lean bool) string {
	if lean {
		return LaunchLean
	}
	return LaunchNative
}

func (c LaunchConfig) Lean() bool { return c.Profile == LaunchLean }

func (c LaunchConfig) Fingerprint() string {
	profile := c.Profile
	if profile == "" {
		profile = LaunchNative
	}
	if len(c.ExcludedSkills) > 0 {
		sum := sha256.Sum256([]byte(strings.Join(c.ExcludedSkills, "\n")))
		profile += "+skills:" + hex.EncodeToString(sum[:8])
	}
	if c.Isolation != "" {
		profile += "+isolation:" + c.Isolation
	}
	return profile
}

type NativeLaunch struct {
	SkillOverrides               map[string]string `json:"skillOverrides,omitempty"`
	AlwaysLoadCollaborationTools bool              `json:"alwaysLoadCollaborationTools,omitempty"`
	CodexConfig                  []string          `json:"codexConfig,omitempty"`
	Isolation                    string            `json:"isolation,omitempty"`
	Context                      *ClaudeContext    `json:"context,omitempty"`
	DisallowedTools              []string          `json:"disallowedTools,omitempty"`
}

// ClaudeSettings is the flag-settings overlay of a Claude launch: --settings
// for a turn, options.settings for an ACP session.
func (n NativeLaunch) ClaudeSettings() ClaudeSettings {
	return ClaudeSettings{ClaudeContext: n.Context, SkillOverrides: n.SkillOverrides}
}

func (c LaunchConfig) Native() NativeLaunch {
	var launch NativeLaunch
	if c.Kind == Claude {
		launch.AlwaysLoadCollaborationTools = c.Lean()
		if c.Isolation == IsolationStrict {
			launch.Isolation = c.Isolation
			launch.Context = strictClaudeContext()
			launch.DisallowedTools = slices.Clone(strictDisallowedTools)
		}
		if len(c.ExcludedSkills) > 0 {
			launch.SkillOverrides = make(map[string]string, len(c.ExcludedSkills))
			for _, name := range c.ExcludedSkills {
				launch.SkillOverrides[name] = "off"
			}
		}
	}
	return launch
}

// ClaudeSettings is the part of a session's flag settings that the launch
// configuration decides.
type ClaudeSettings struct {
	*ClaudeContext
	SkillOverrides map[string]string `json:"skillOverrides,omitempty"`
}

func (s ClaudeSettings) Empty() bool { return s.ClaudeContext == nil && len(s.SkillOverrides) == 0 }

type claudeSettings struct {
	ClaudeSettings
	Sandbox *claudeSandboxSettingsValue `json:"sandbox,omitempty"`
}

type claudeSandboxSettingsValue struct {
	Enabled                  bool                     `json:"enabled"`
	AutoAllowBashIfSandboxed bool                     `json:"autoAllowBashIfSandboxed"`
	AllowUnsandboxedCommands bool                     `json:"allowUnsandboxedCommands"`
	Filesystem               *claudeSandboxFilesystem `json:"filesystem,omitempty"`
}

func (s claudeSettings) empty() bool { return s.Sandbox == nil && s.ClaudeSettings.Empty() }

func (s claudeSettings) encode() (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}
