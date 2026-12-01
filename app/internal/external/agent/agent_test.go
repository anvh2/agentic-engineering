package agent

import "testing"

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
