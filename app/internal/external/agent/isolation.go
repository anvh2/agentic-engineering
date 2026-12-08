package agent

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

// Launch profiles. NATIVE launches each harness exactly as the user configured
// it. LEAN keeps every native tool, bundled skill, the authentication, project
// instructions, sandbox, permission rules, the app's MCP server and telemetry,
// and leaves out personal configuration that an assignment never needs (M1.1
// audit G1–G3).
//
// A native session is resumed only under the launch profile it was created
// with: Claude records its system prompt when a session is created
// (--system-prompt-snapshot, on by default in Claude Code 2.1.332) and Codex
// keeps its thread configuration, so a session resumed under another profile
// would silently keep the old composition (G4). The version suffix changes
// whenever the LEAN set changes, so a session from an older set is not resumed.
const (
	LaunchNative = "NATIVE"
	LaunchLean   = "LEAN/1"
)

// LaunchProfile names the launch configuration the adapters apply to spec.
func (spec TurnSpec) LaunchProfile() string { return LaunchProfileFor(spec.Lean) }

// LaunchProfileFor names the launch configuration of a turn with or without
// the LEAN profile.
func LaunchProfileFor(lean bool) string {
	if lean {
		return LaunchLean
	}
	return LaunchNative
}

// claudeSettings is the --settings value of a turn. NATIVE sets only the
// sandbox of an implement or review turn. LEAN adds three settings of the
// Claude Code 2.1.332 settings schema; settings given with --settings outrank
// user, project and local settings:
//   - autoMemoryEnabled false: the user's auto-memory directory is neither read
//     nor written;
//   - disableClaudeAiConnectors true: claude.ai connectors are neither fetched
//     nor connected;
//   - skillOverrides "name-only": personal and claude.ai-synced skills stay
//     listed and invocable, without their descriptions.
//
// Field order keeps the NATIVE JSON byte-identical to earlier releases.
type claudeSettings struct {
	Sandbox                   *claudeSandboxSettingsValue `json:"sandbox,omitempty"`
	AutoMemoryEnabled         *bool                       `json:"autoMemoryEnabled,omitempty"`
	DisableClaudeAiConnectors bool                        `json:"disableClaudeAiConnectors,omitempty"`
	SkillOverrides            map[string]string           `json:"skillOverrides,omitempty"`
}

type claudeSandboxSettingsValue struct {
	Enabled                  bool                     `json:"enabled"`
	AutoAllowBashIfSandboxed bool                     `json:"autoAllowBashIfSandboxed"`
	AllowUnsandboxedCommands bool                     `json:"allowUnsandboxedCommands"`
	Filesystem               *claudeSandboxFilesystem `json:"filesystem,omitempty"`
}

// applyLean adds the LEAN keys to settings.
func (s *claudeSettings) applyLean(skills map[string]string) {
	disabled := false
	s.AutoMemoryEnabled = &disabled
	s.DisableClaudeAiConnectors = true
	if len(skills) > 0 {
		s.SkillOverrides = skills
	}
}

func (s claudeSettings) empty() bool {
	return s.Sandbox == nil && s.AutoMemoryEnabled == nil && !s.DisableClaudeAiConnectors && len(s.SkillOverrides) == 0
}

func (s claudeSettings) encode() (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}

// Skill override bounds. A name that does not look like a skill name is
// skipped, not quoted into the settings.
const (
	maxSkillOverrides  = 256
	skillManifestBytes = 1 << 20
	syncedSkillsPrefix = "anthropic-skills:"
)

var skillName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// claudeConfigDirectory is the configuration directory the child process
// reads: the runtime never passes CLAUDE_CONFIG_DIR to it (see CleanEnv), so
// it is the one under HOME.
func claudeConfigDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

// userSkillOverrides sets every personal and claude.ai-synced skill found in
// the Claude configuration directory to "name-only". Names are discovered at
// launch, never hardcoded. Bundled, plugin and project skills are not listed,
// so they keep their descriptions. Unreadable entries are skipped: an override
// only shortens a listing, so a missing one costs tokens, never correctness.
//
// Personal skills are <dir>/skills/<name>/SKILL.md. Synced skills are listed
// in <dir>/skills/synced/<account>/manifest.json and answer to
// "anthropic-skills:<name>", the qualified name Claude Code matches first.
func userSkillOverrides(directory string) map[string]string {
	if directory == "" {
		return nil
	}
	names := map[string]bool{}
	skills := filepath.Join(directory, "skills")
	entries, _ := os.ReadDir(skills)
	for _, entry := range entries {
		name := entry.Name()
		if name == "synced" || !skillName.MatchString(name) {
			continue
		}
		if info, err := os.Stat(filepath.Join(skills, name, "SKILL.md")); err == nil && info.Mode().IsRegular() {
			names[name] = true
		}
	}
	accounts, _ := os.ReadDir(filepath.Join(skills, "synced"))
	for _, account := range accounts {
		for _, name := range syncedSkillNames(filepath.Join(skills, "synced", account.Name())) {
			names[syncedSkillsPrefix+name] = true
		}
	}
	if len(names) == 0 {
		return nil
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	overrides := make(map[string]string, min(len(sorted), maxSkillOverrides))
	for _, name := range sorted[:min(len(sorted), maxSkillOverrides)] {
		overrides[name] = "name-only"
	}
	return overrides
}

// syncedSkillNames reads the skill names of one synced account directory.
func syncedSkillNames(directory string) []string {
	file, err := os.Open(filepath.Join(directory, "manifest.json"))
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	var manifest struct {
		Skills []struct {
			Name string `json:"name"`
		} `json:"skills"`
	}
	data, err := io.ReadAll(io.LimitReader(file, skillManifestBytes+1))
	if err != nil || len(data) > skillManifestBytes || json.Unmarshal(data, &manifest) != nil {
		return nil
	}
	var names []string
	for _, skill := range manifest.Skills {
		if skillName.MatchString(skill.Name) {
			names = append(names, skill.Name)
		}
	}
	return names
}

// codexLeanArgs are the configuration overrides LEAN adds to a Codex launch
// (codex-cli 0.174.0, verified with `codex debug prompt-input`): ChatGPT apps
// and plugin bundles are disabled, and the workspace-write sandbox keeps its
// network closed whatever the user configuration says. The user
// configuration, its MCP servers, the telemetry profile, authentication,
// rules and project AGENTS.md are untouched.
func codexLeanArgs() []string {
	return []string{"-c", "features.apps=false", "-c", "features.plugins=false",
		"-c", "sandbox_workspace_write.network_access=false"}
}
