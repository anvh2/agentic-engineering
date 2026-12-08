package agent

import "encoding/json"

// PreviewClaudeRoleSettings renders a candidate native settings payload.
// It is deliberately not used for execution until the installed CLI's
// skillOverrides semantics and settings precedence are verified.
func PreviewClaudeRoleSettings(names []string) ([]byte, error) {
	config, err := NormalizeRoleCapabilities(names)
	if err != nil {
		return nil, err
	}
	if len(config.ExcludedSkills) == 0 {
		return []byte("{}"), nil
	}
	overrides := make(map[string]string, len(config.ExcludedSkills))
	for _, name := range config.ExcludedSkills {
		overrides[name] = "off"
	}
	return json.Marshal(struct {
		SkillOverrides map[string]string `json:"skillOverrides"`
	}{SkillOverrides: overrides})
}
