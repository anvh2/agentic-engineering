package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRedactLine(t *testing.T) {
	// Fixtures are assembled at run time so that no credential-shaped literal is
	// committed.
	body := strings.Repeat("a1B2", 12)
	cases := []struct {
		name   string
		secret string
	}{
		{name: "turn token", secret: "turn-token-value"},
		{
			name:   "private key",
			secret: "-----BEGIN RSA " + `PRIVATE KEY-----\nMIIE\n-----END RSA ` + "PRIVATE KEY-----",
		},
		{name: "aws access key", secret: "AKIA" + strings.Repeat("Q", 16)},
		{name: "github token", secret: "ghp_" + body},
		{name: "github fine-grained token", secret: "github_pat_" + body},
		{name: "model provider key", secret: "sk-ant-" + body},
		{name: "slack token", secret: "xoxb-" + body},
		{name: "google key", secret: "AIza" + strings.Repeat("b", 35)},
		{name: "json web token", secret: "eyJ" + body + ".eyJ" + body + "." + body},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := redactLine([]byte(`{"output":"before `+tc.secret+` after"}`), "turn-token-value")
			var event struct {
				Output string `json:"output"`
			}
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatalf("redacted line is not JSON: %v: %s", err, line)
			}
			if event.Output != "before "+redacted+" after" {
				t.Fatalf("output = %q", event.Output)
			}
		})
	}

	header := redactLine([]byte(`{"output":"Authorization: Bearer `+body+`"}`), "")
	if string(header) != `{"output":"Authorization: Bearer `+redacted+`"}` {
		t.Fatalf("bearer header = %s", header)
	}
	for _, text := range []string{
		`{"output":"go test ./... ok  github.com/example/module  0.4s"}`,
		`{"output":"commit 4a278a7f1ee2d0ec195b18419e8b12e7e23eda75 task-sk-1"}`,
		`{"output":"the bearer token is per turn"}`,
	} {
		if got := redactLine([]byte(text), ""); string(got) != text {
			t.Errorf("ordinary text changed: %s", got)
		}
	}
}
