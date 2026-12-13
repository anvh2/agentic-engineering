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

// Runtime optimization profiles. Neither changes a native capability: both
// launch the harness with the user's own tools, skills, plugins, apps, memory,
// connectors, MCP servers, authentication, project instructions, sandbox and
// permission rules. LEAN reduces only Agentic Engineering's own overhead: the
// collaboration tools are loaded up front, so Claude needs no ToolSearch
// round-trip, and the runtime adds scoped reading guidance.
//
// The version suffix changes whenever what LEAN launches changes. LEAN/1
// disabled native capabilities; a LEAN/1 session must never be resumed.
const (
	LaunchNative = "NATIVE"
	LaunchLean   = "LEAN/2"
)

// Bounds of explicit launch overrides, matching the role preferences the
// Environment Doctor stores (PR #152).
const maxExcludedSkills = 1024

var (
	// ErrLaunchOverrideUnsupported is returned for an explicit override the
	// harness cannot enforce. It is refused, never silently ignored.
	ErrLaunchOverrideUnsupported = errors.New("the native harness cannot enforce this launch override")
	// ErrInvalidLaunchOverride is returned for a malformed override.
	ErrInvalidLaunchOverride = errors.New("invalid launch override")

	launchSkillName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
)

// LaunchPreferences are the owner's explicit overrides of native defaults for
// one role and harness. The zero value inherits every native default. The
// runtime does not discover or store them: the Environment Doctor (PR #152)
// owns discovery, role preferences and their storage, and hands them to
// ResolveLaunch.
type LaunchPreferences struct {
	// ExcludedSkills are native skills turned off for this role, by the name
	// the harness lists them under. Absent skills inherit.
	ExcludedSkills []string
}

// LaunchConfig is the effective launch configuration of one native turn and
// the single contract between configuration preview and execution: a preview
// renders Native() of the same value the runtime launches with. It combines,
// in order:
//
//  1. native defaults: whatever the user's own harness configuration enables,
//     never enumerated or changed by the runtime;
//  2. explicit owner preferences for the agent's role and harness;
//  3. the runtime optimization profile, NATIVE or LEAN.
//
// Build it with ResolveLaunch; the zero value is NATIVE with native defaults.
type LaunchConfig struct {
	Kind           Kind     `json:"kind"`
	Profile        string   `json:"profile"`
	ExcludedSkills []string `json:"excludedSkills,omitempty"`
}

// ResolveLaunch builds the effective launch configuration of a turn. Overrides
// are validated, sorted and deduplicated. An override the harness cannot
// enforce is an error: Claude enforces skill exclusions through its
// skillOverrides setting (verified offline with Claude Code 2.1.332); Codex
// has no verified per-launch skill exclusion, so any exclusion fails there.
func ResolveLaunch(kind Kind, lean bool, preferences LaunchPreferences) (LaunchConfig, error) {
	config := LaunchConfig{Kind: kind, Profile: LaunchProfileFor(lean)}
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

// LaunchProfileFor names the runtime optimization profile of a turn.
func LaunchProfileFor(lean bool) string {
	if lean {
		return LaunchLean
	}
	return LaunchNative
}

// Lean reports whether the config uses the LEAN profile.
func (c LaunchConfig) Lean() bool { return c.Profile == LaunchLean }

// Fingerprint identifies everything in the config that a native session keeps
// once created: Claude records its system prompt and tool listing at creation
// (--system-prompt-snapshot, on by default in Claude Code 2.1.332) and Codex
// keeps its thread configuration. A session is resumed only under the same
// fingerprint. Without overrides it is the profile name, which is what
// sessions recorded before overrides existed carry.
func (c LaunchConfig) Fingerprint() string {
	profile := c.Profile
	if profile == "" {
		profile = LaunchNative
	}
	if len(c.ExcludedSkills) == 0 {
		return profile
	}
	sum := sha256.Sum256([]byte(strings.Join(c.ExcludedSkills, "\n")))
	return profile + "+skills:" + hex.EncodeToString(sum[:8])
}

// NativeLaunch is what a LaunchConfig asks of its harness: exactly the
// provider-specific settings the runtime applies, for a preview to show.
type NativeLaunch struct {
	// SkillOverrides is Claude's --settings skillOverrides object.
	SkillOverrides map[string]string `json:"skillOverrides,omitempty"`
	// AlwaysLoadCollaborationTools sets alwaysLoad on the app's Claude MCP
	// server entry, so its tool schemas are not deferred behind ToolSearch.
	AlwaysLoadCollaborationTools bool `json:"alwaysLoadCollaborationTools,omitempty"`
	// CodexConfig are -c overrides added to a Codex launch. None today: no
	// optimization or verified override needs one.
	CodexConfig []string `json:"codexConfig,omitempty"`
}

// Native renders the config for its harness.
func (c LaunchConfig) Native() NativeLaunch {
	var launch NativeLaunch
	if c.Kind == Claude {
		launch.AlwaysLoadCollaborationTools = c.Lean()
		if len(c.ExcludedSkills) > 0 {
			launch.SkillOverrides = make(map[string]string, len(c.ExcludedSkills))
			for _, name := range c.ExcludedSkills {
				launch.SkillOverrides[name] = "off"
			}
		}
	}
	return launch
}

// claudeSettings is the --settings value of a Claude turn: the sandbox of an
// implement or review turn and the owner's explicit skill overrides. Settings
// given with --settings outrank user, project and local settings. Field order
// keeps the NATIVE JSON byte-identical to earlier releases.
type claudeSettings struct {
	Sandbox        *claudeSandboxSettingsValue `json:"sandbox,omitempty"`
	SkillOverrides map[string]string           `json:"skillOverrides,omitempty"`
}

type claudeSandboxSettingsValue struct {
	Enabled                  bool                     `json:"enabled"`
	AutoAllowBashIfSandboxed bool                     `json:"autoAllowBashIfSandboxed"`
	AllowUnsandboxedCommands bool                     `json:"allowUnsandboxedCommands"`
	Filesystem               *claudeSandboxFilesystem `json:"filesystem,omitempty"`
}

func (s claudeSettings) empty() bool { return s.Sandbox == nil && len(s.SkillOverrides) == 0 }

func (s claudeSettings) encode() (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}
