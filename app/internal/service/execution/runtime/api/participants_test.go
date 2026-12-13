package runtime

import (
	"encoding/json"
	"testing"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func TestParticipantJSONUsesUsername(t *testing.T) {
	raw, err := json.Marshal(Participant{Username: "m1-claude-dev", Agent: "CLAUDE", Role: "Developer", Duty: runtimemodel.DutyAssignee})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["username"] != "m1-claude-dev" || got["duty"] != "ASSIGNEE" || got["agent"] != "CLAUDE" {
		t.Fatalf("participant JSON = %s", raw)
	}
}
