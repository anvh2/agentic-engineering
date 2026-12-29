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

// ClaudeContext holds the settings that decide what a Claude session loads
// into its context. Each is a documented Claude Code setting applied as
// flag settings for one session; the Owner's settings files are not read
// for them and not changed.
type ClaudeContext struct {
	// AutoMemoryEnabled false stops the session reading or writing the
	// auto-memory directory. Antra's approved knowledge replaces it. Nil
	// leaves the native default, so the key is not sent.
	AutoMemoryEnabled *bool `json:"autoMemoryEnabled,omitempty"`
	// DisableClaudeAiConnectors keeps the account's claude.ai connectors
	// (mail, calendar, documents) out of the session.
	DisableClaudeAiConnectors bool `json:"disableClaudeAiConnectors,omitempty"`
	// SkillListingMaxDescChars and SkillListingBudgetFraction shorten the
	// skill listing. Every skill stays listed and invocable; only the
	// descriptions are cut to fit the budget.
	SkillListingMaxDescChars   int     `json:"skillListingMaxDescChars,omitempty"`
	SkillListingBudgetFraction float64 `json:"skillListingBudgetFraction,omitempty"`
}

const maxExcludedSkills = 1024

var (
	ErrLaunchOverrideUnsupported = errors.New("the native harness cannot enforce this launch override")
	ErrInvalidLaunchOverride     = errors.New("invalid launch override")

	launchSkillName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
)

type LaunchPreferences struct {
	ExcludedSkills []string
	// Isolation is the Owner's choice for Claude. The zero value is
	// Optimized, which keeps the STRICT/1 set. Codex ignores it.
	Isolation IsolationChoice
	// RequireExclusions refuses a launch whose harness cannot enforce a saved
	// exclusion, instead of recording it as not applied.
	RequireExclusions bool
}

type LaunchConfig struct {
	Kind           Kind     `json:"kind"`
	Profile        string   `json:"profile"`
	ExcludedSkills []string `json:"excludedSkills,omitempty"`
	// UnenforcedSkills are saved exclusions the harness cannot enforce. They
	// change nothing in the session and are kept only so the preview, the
	// turn record and the chat can say they were not applied.
	UnenforcedSkills []string `json:"unenforcedSkills,omitempty"`
	Isolation        string   `json:"isolation,omitempty"`
	// IsolationLevers are the levers Isolation applies, so Native can rebuild
	// the settings from a stored configuration.
	IsolationLevers []Lever `json:"isolationLevers,omitempty"`
}

func ResolveLaunch(kind Kind, lean bool, preferences LaunchPreferences) (LaunchConfig, error) {
	config := LaunchConfig{Kind: kind, Profile: LaunchProfileFor(lean)}
	if kind == Claude {
		levers, err := preferences.Isolation.resolve()
		if err != nil {
			return LaunchConfig{}, err
		}
		config.Isolation = isolationToken(levers)
		config.IsolationLevers = levers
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
		names := slices.Compact(slices.Sorted(slices.Values(preferences.ExcludedSkills)))
		// An exclusion the harness cannot enforce is a preference by default:
		// reported, never pretended and not a reason to refuse the turn. The
		// Owner can make it a requirement.
		if kind != Claude && preferences.RequireExclusions {
			return LaunchConfig{}, fmt.Errorf("%w: %s skill exclusions", ErrLaunchOverrideUnsupported, kind.Label())
		}
		if kind == Claude {
			config.ExcludedSkills = names
		} else {
			config.UnenforcedSkills = names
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
		if c.Isolation != "" {
			levers := c.IsolationLevers
			if c.Isolation == IsolationStrict && len(levers) == 0 {
				// A configuration stored before levers existed: STRICT/1 is the full set.
				levers = allLevers
			}
			launch.Isolation = c.Isolation
			launch.Context, launch.DisallowedTools = claudeIsolation(levers)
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
