package agent

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

var ErrRoleSkillExclusionUnsupported = errors.New("native role skill exclusion is not verified")

var capabilitySkillName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)

// RoleCapabilities is normalized desired configuration. Empty exclusions preserve
// native defaults. A nonempty set requires a verified provider-specific adapter.
type RoleCapabilities struct {
	ExcludedSkills []string
}

func NormalizeRoleCapabilities(names []string) (RoleCapabilities, error) {
	if len(names) > 1024 {
		return RoleCapabilities{}, errors.New("too many role skill exclusions")
	}
	for _, name := range names {
		if !capabilitySkillName.MatchString(name) {
			return RoleCapabilities{}, errors.New("invalid role skill name")
		}
	}
	normalized := slices.Clone(names)
	slices.Sort(normalized)
	normalized = slices.Compact(normalized)
	return RoleCapabilities{ExcludedSkills: normalized}, nil
}

// ValidateNativeSupport prevents an adapter from silently ignoring desired
// exclusions. No provider is enabled until its override semantics are verified.
func (c RoleCapabilities) ValidateNativeSupport(kind string) error {
	if len(c.ExcludedSkills) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrRoleSkillExclusionUnsupported, kind)
}
