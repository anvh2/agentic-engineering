package tools

import (
	"strings"
	"testing"
)

func TestProductionDependencyBoundaries(t *testing.T) {
	violations, err := dependencyViolations("..", "api", "cmd", "internal", "db")
	if err != nil {
		t.Fatal(err)
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}

func TestModuleBoundaries(t *testing.T) {
	const internal = module + "internal/"
	for _, tc := range []struct {
		source, target string
		want           bool
	}{
		{"service/execution/workflow", "service/execution/runtime", true},
		{"service/execution/runtime", "service/execution/workflow", false},
		{"service/execution/runtime", "service/knowledge", false},
		{"service/execution/runtime", "api:knowledge", true},
		{"service/execution/workflow", "service/observability/budget", true},
		{"service/delivery", "service/execution/models", true},
		{"service/delivery", "service/execution/workflow", false},
		{"service/execution/models", "service/delivery", false},
		{"api/delivery", "models", true},
		{"api/delivery", "service/delivery", false},
		{"api/delivery", "store", false},
		{"models", "api:delivery", false},
		{"store/sqlite", "api:delivery", true},
		{"store/sqlite", "service/delivery", false},
		{"store/sqlite", "service/execution/models", false},
		{"handler/desktop", "store/sqlite", false},
	} {
		target := internal + tc.target
		if contract, ok := strings.CutPrefix(tc.target, "api:"); ok {
			target = module + "api/" + contract
		}
		if got := allowed(tc.source, target); got != tc.want {
			t.Errorf("%s importing %s: allowed = %t, want %t", tc.source, tc.target, got, tc.want)
		}
	}
}
