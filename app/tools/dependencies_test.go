package tools

import "testing"

func TestProductionDependencyBoundaries(t *testing.T) {
	violations, err := dependencyViolations("..", "cmd", "internal", "db")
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
		{"service/execution/runtime", "service/knowledge/api", true},
		{"service/execution/workflow", "service/observability/budget", true},
		{"service/delivery/api", "service/delivery/model", true},
		{"service/delivery/api", "service/delivery", false},
		{"service/delivery/api", "store", false},
		{"service/delivery/model", "service/delivery/api", false},
		{"store/sqlite", "service/delivery/api", true},
		{"store/sqlite", "service/delivery", false},
		{"store/sqlite", "service/delivery/model", true},
	} {
		if got := allowed(tc.source, internal+tc.target); got != tc.want {
			t.Errorf("%s importing %s: allowed = %t, want %t", tc.source, tc.target, got, tc.want)
		}
	}
}
