package main

import (
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
)

func TestProjectMemoryIsMeasuredWithinItsTurnBudget(t *testing.T) {
	f, err := openFixture(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.db.Close() })
	result, err := measureMemory(t.Context(), &f)
	if err != nil {
		t.Fatal(err)
	}
	if result.Sections == 0 || result.TextBytes == 0 || result.IndexBytes < result.TextBytes || result.Rebuild.MedianUS == 0 || result.Update.MedianUS == 0 {
		t.Errorf("index = %+v", result)
	}
	if len(result.TurnBytes) != 5 {
		t.Errorf("scenarios = %v", result.TurnBytes)
	}
	for scenario, size := range result.TurnBytes {
		if size == 0 || size > api.DefaultTurnBytes {
			t.Errorf("%s used %d bytes of a turn's %d", scenario, size, api.DefaultTurnBytes)
		}
	}
}
