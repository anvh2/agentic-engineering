package agent

import (
	"encoding/json"
	"testing"
)

func TestObservedModelReadsOnlyTheInitEvent(t *testing.T) {
	init := Event{Type: "system", Raw: json.RawMessage(`{"type":"system","subtype":"init","model":"claude-haiku-4-5-20251001","session_id":"s"}`)}
	if got, ok := ObservedModel(init); !ok || got != "claude-haiku-4-5-20251001" {
		t.Fatalf("init model = %q, %v", got, ok)
	}
	for name, event := range map[string]Event{
		"another system event": {Type: "system", Raw: json.RawMessage(`{"type":"system","subtype":"status","model":"x"}`)},
		"an assistant message": {Type: "assistant", Raw: json.RawMessage(`{"type":"assistant","message":{"model":"claude-opus"}}`)},
		"init without a model": {Type: "system", Raw: json.RawMessage(`{"type":"system","subtype":"init"}`)},
		"malformed":            {Type: "system", Raw: json.RawMessage(`{`)},
		"a codex event":        {Type: "thread.started", Raw: json.RawMessage(`{"type":"thread.started","thread_id":"t"}`)},
	} {
		if got, ok := ObservedModel(event); ok {
			t.Errorf("%s must not yield a model, got %q", name, got)
		}
	}
}

func TestCheckModel(t *testing.T) {
	cases := []struct{ requested, observed, want string }{
		{"claude-haiku-4-5", "claude-haiku-4-5-20251001", ModelMatch},
		{"haiku", "claude-haiku-4-5-20251001", ModelMatch},
		{"Claude-Haiku-4-5-20251001", "claude-haiku-4-5-20251001", ModelMatch},
		{"sonnet", "claude-haiku-4-5-20251001", ModelMismatch},
		{"claude-opus-4-1", "claude-haiku-4-5-20251001", ModelMismatch},
		{"", "claude-fable-5-2", ModelDefault},
		{"claude-haiku-4-5", "", ModelUnavailable},
		{"", "", ModelUnavailable},
	}
	for _, tc := range cases {
		if got := CheckModel(tc.requested, tc.observed); got != tc.want {
			t.Errorf("CheckModel(%q, %q) = %s, want %s", tc.requested, tc.observed, got, tc.want)
		}
	}
}
