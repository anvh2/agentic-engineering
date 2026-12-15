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
)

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
}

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
	if len(c.ExcludedSkills) == 0 {
		return profile
	}
	sum := sha256.Sum256([]byte(strings.Join(c.ExcludedSkills, "\n")))
	return profile + "+skills:" + hex.EncodeToString(sum[:8])
}

type NativeLaunch struct {
	SkillOverrides               map[string]string `json:"skillOverrides,omitempty"`
	AlwaysLoadCollaborationTools bool              `json:"alwaysLoadCollaborationTools,omitempty"`
	CodexConfig                  []string          `json:"codexConfig,omitempty"`
}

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
