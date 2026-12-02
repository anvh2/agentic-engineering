package agent

import (
	"strings"
	"testing"
)

func TestModelRejected(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{text: `Codex turn failed: {"code":"model_not_in_accessible_catalog"}`, want: true},
		{text: "Claude turn failed: There's an issue with the selected model (x). It may not exist.", want: true},
		{text: "Codex turn failed: stream disconnected"},
		{text: "Claude turn failed: the model produced no output"},
		{text: ""},
	}
	for _, tc := range cases {
		if got := ModelRejected(tc.text); got != tc.want {
			t.Errorf("ModelRejected(%q) = %t, want %t", tc.text, got, tc.want)
		}
	}
}

func TestTurnEnvExportsOnlyWellFormedTraceContext(t *testing.T) {
	trace := "0123456789abcdef0123456789abcdef"
	valid := "00-" + trace + "-0123456789abcdef-01"
	env := func(spec TurnSpec) map[string]string {
		out := map[string]string{}
		for _, kv := range TurnEnv(spec, nil) {
			if k, v, ok := strings.Cut(kv, "="); ok {
				out[k] = v
			}
		}
		return out
	}
	got := env(TurnSpec{Traceparent: valid})
	if got["TRACEPARENT"] != valid || got["AE_TRACE_ID"] != trace {
		t.Fatalf("trace context not exported: %q %q", got["TRACEPARENT"], got["AE_TRACE_ID"])
	}
	for _, bad := range []string{"", "garbage", "00-short-0123456789abcdef-01", "00-" + trace + "-short-01"} {
		got := env(TurnSpec{Traceparent: bad})
		if _, ok := got["TRACEPARENT"]; ok {
			t.Errorf("malformed %q must not be exported", bad)
		}
		if _, ok := got["AE_TRACE_ID"]; ok {
			t.Errorf("malformed %q must not export a trace id", bad)
		}
	}
}
