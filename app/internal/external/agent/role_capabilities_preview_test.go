package agent

import "testing"

func TestPreviewClaudeRoleSettings(t *testing.T) {
	for _, tc := range []struct {
		names []string
		want string
	}{
		{nil, "{}"},
		{[]string{"z", "a", "z"}, `{"skillOverrides":{"a":"off","z":"off"}}`},
	} {
		got, err := PreviewClaudeRoleSettings(tc.names)
		if err != nil || string(got) != tc.want {
			t.Fatalf("preview = %s, %v; want %s", got, err, tc.want)
		}
	}
	if _, err := PreviewClaudeRoleSettings([]string{"../invalid"}); err == nil {
		t.Fatal("invalid skill accepted")
	}
}
