package agent

import (
	"errors"
	"slices"
	"testing"
)

func TestNormalizeRoleCapabilities(t *testing.T) {
	input := []string{"z", "a", "z"}
	got, err := NormalizeRoleCapabilities(input)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.ExcludedSkills, []string{"a", "z"}) {
		t.Fatalf("unexpected exclusions: %v", got.ExcludedSkills)
	}
	if !slices.Equal(input, []string{"z", "a", "z"}) {
		t.Fatal("normalization mutated caller input")
	}
	for _, name := range []string{"", "../skill", "a b", "*"} {
		if _, err := NormalizeRoleCapabilities([]string{name}); err == nil {
			t.Fatalf("accepted invalid skill name %q", name)
		}
	}
}

func TestRoleCapabilitiesNativeSupport(t *testing.T) {
	for _, kind := range []string{"Claude", "Codex"} {
		if err := (RoleCapabilities{}).ValidateNativeSupport(kind); err != nil {
			t.Fatalf("native defaults rejected: %v", err)
		}
		config, err := NormalizeRoleCapabilities([]string{"comfy"})
		if err != nil {
			t.Fatal(err)
		}
		if err := config.ValidateNativeSupport(kind); !errors.Is(err, ErrRoleSkillExclusionUnsupported) {
			t.Fatalf("unsupported exclusion must fail explicitly: %v", err)
		}
	}
}
