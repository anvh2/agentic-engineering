package apperr

import "testing"

func TestCatalogHasUniqueCodesAndMessages(t *testing.T) {
	seen := make(map[string]Code, len(messages)-1)
	for code := Internal; code < end; code++ {
		key := code.Error()
		if key == "" {
			t.Errorf("code %d is missing a public message", code)
		}
		if previous, exists := seen[key]; exists {
			t.Errorf("codes %d and %d share %q", previous, code, key)
		}
		seen[key] = code
	}
}
