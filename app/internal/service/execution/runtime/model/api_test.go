package coordination

import (
	"encoding/json"
	"testing"
)

func TestParticipantJSONUsesUsernameAndKeepsTheDeprecatedAlias(t *testing.T) {
	raw, err := json.Marshal(Participant{Username: "m1-claude-dev", Handle: "m1-claude-dev", Agent: "CLAUDE", Role: "Developer", Duty: DutyAssignee})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["username"] != "m1-claude-dev" || got["handle"] != "m1-claude-dev" || got["duty"] != "ASSIGNEE" || got["agent"] != "CLAUDE" {
		t.Fatalf("participant JSON = %s", raw)
	}
}
