package agent

import (
	"encoding/json"
	"testing"
)

func TestObservedModelReadsOnlyTheInitEvent(t *testing.T) {
	init := Event{
		Type: "system",
		Raw:  json.RawMessage(`{"type":"system","subtype":"init","model":"claude-haiku-4-5-20251001","session_id":"s"}`),
	}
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
	cases := []struct{ name, requested, observed, want string }{
		{"exact", "claude-haiku-4-5-20251001", "claude-haiku-4-5-20251001", ModelMatch},
		{"case and spacing", " Claude-Haiku-4-5-20251001 ", "claude-haiku-4-5-20251001", ModelMatch},
		{"undated version", "claude-haiku-4-5", "claude-haiku-4-5-20251001", ModelFamilyMatch},
		{"family alias", "haiku", "claude-haiku-4-5-20251001", ModelFamilyMatch},
		{"alias with window suffix", "sonnet[1m]", "claude-sonnet-4-5-20250929", ModelFamilyMatch},
		{"legacy name order", "claude-3-5-haiku", "claude-3-5-haiku-20241022", ModelFamilyMatch},
		{"new family names", "fable", "claude-fable-5-2", ModelFamilyMatch},
		{"wrong family alias", "sonnet", "claude-haiku-4-5-20251001", ModelMismatch},
		{"wrong family", "claude-opus-4-1", "claude-haiku-4-5-20251001", ModelMismatch},
		{"older minor is not a prefix match", "claude-haiku-4", "claude-haiku-4-5-20251001", ModelMismatch},
		{"another date of the same version", "claude-haiku-4-5-20250101", "claude-haiku-4-5-20251001", ModelMismatch},
		{"another major version", "claude-sonnet-4-5", "claude-sonnet-5-5", ModelMismatch},
		{"a substring is not a match", "opus", "my-opus-proxy", ModelUnresolved},
		{"unknown request format", "gpt-5.6-luna", "claude-haiku-4-5-20251001", ModelUnresolved},
		{"unknown identical", "gpt-5.6-luna", "gpt-5.6-luna", ModelMatch},
		{"unknown observed format", "haiku", "some-proxy-model", ModelUnresolved},
		{"nothing requested", "", "claude-fable-5-2", ModelDefault},
		{"nothing observed", "claude-haiku-4-5", "", ModelUnavailable},
		{"nothing at all", "", "", ModelUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckModel(tc.requested, tc.observed); got != tc.want {
				t.Errorf("CheckModel(%q, %q) = %s, want %s", tc.requested, tc.observed, got, tc.want)
			}
		})
	}
}

func TestObservedEffortRequiresProviderResponse(t *testing.T) {
	observed := Event{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"high"}`)}
	if got, ok := ObservedEffort(observed); !ok || got != "high" || CheckEffort("high", got) != ModelMatch {
		t.Fatalf("observed effort: %q %v", got, ok)
	}
	for _, event := range []Event{
		{Type: "effort.requested", Raw: json.RawMessage(`{"effort":"high"}`)},
		{Type: "effort.observed", Raw: json.RawMessage(`{"effort":"HIGH"}`)},
		{Type: "effort.observed", Raw: json.RawMessage(`{"effort":""}`)},
	} {
		if _, ok := ObservedEffort(event); ok {
			t.Fatalf("unverified effort accepted: %+v", event)
		}
	}
	if CheckEffort("high", "") != ModelUnavailable || CheckEffort("high", "low") != ModelMismatch {
		t.Fatal("effort coverage or mismatch incorrectly classified")
	}
}

func TestObservedCompactionRecognizesNativeReports(t *testing.T) {
	claude := Event{
		Type: "system",
		Raw:  json.RawMessage(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":151000}}`),
	}
	if c, ok := ObservedCompaction(claude); !ok || c.Trigger != "auto" || c.PreTokens == nil || *c.PreTokens != 151000 {
		t.Fatalf("Claude compact_boundary: %+v %v", c, ok)
	}
	codex := Event{
		Type: compactionEvent,
		Raw:  json.RawMessage(`{"type":"context.compacted","trigger":"native"}`),
	}
	if c, ok := ObservedCompaction(codex); !ok || c.Trigger != "native" || c.PreTokens != nil {
		t.Fatalf("Codex thread/compacted: %+v %v", c, ok)
	}
	for _, event := range []Event{
		{Type: "system", Raw: json.RawMessage(`{"type":"system","subtype":"init"}`)},
		{Type: compactionEvent, Raw: json.RawMessage(`{}`)},
		{Type: "assistant", Raw: json.RawMessage(`{"subtype":"compact_boundary"}`)},
	} {
		if _, ok := ObservedCompaction(event); ok {
			t.Fatalf("not a compaction: %+v", event)
		}
	}
}
