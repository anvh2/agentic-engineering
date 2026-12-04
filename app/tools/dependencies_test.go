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
