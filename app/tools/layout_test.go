package tools

import "testing"

func TestEveryTestFileBelongsToACodeFile(t *testing.T) {
	violations, err := testLayoutViolations("..", "cmd", "internal", "db", "tools")
	if err != nil {
		t.Fatal(err)
	}
	for _, violation := range violations {
		t.Error(violation)
	}
}
