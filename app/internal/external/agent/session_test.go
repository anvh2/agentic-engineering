package agent

import "testing"

func TestSessionMissing(t *testing.T) {
	for text, want := range map[string]bool{
		"Claude turn failed: No conversation found with session ID: 33a81b24-1b27-4a23-951a-34f1bdaff28f":  true,
		"Error: thread/resume failed: no rollout found for thread id 01a03a94-1d57-76e2-9be7-87e0979fe125": true,
		"thread 01a0 already has an active writer":                                                         false,
		"Claude turn failed: 5-hour limit reached ∙ resets 3am":                                            false,
		"": false,
	} {
		if got := SessionMissing(text); got != want {
			t.Errorf("SessionMissing(%q) = %t, want %t", text, got, want)
		}
	}
}

func TestResumesAcross(t *testing.T) {
	cases := []struct {
		then, now string
		want      bool
	}{
		{then: "2.1.59 (Claude Code)", now: "2.1.59 (Claude Code)", want: true},
		{then: "2.1.59 (Claude Code)", now: "2.1.242 (Claude Code)", want: true},
		{then: "codex-cli 0.87.0", now: "codex-cli 0.142.5", want: true},
		{then: "codex-cli 0.148.0-alpha.21", now: "codex-cli 0.148.0", want: true},
		{then: "2.1", now: "2.1.3", want: true},
		{then: "2.1.60", now: "2.1.59"},
		{then: "2.9.0", now: "3.0.0"},
		{then: "", now: "2.1.59"},
		{then: "unknown", now: "2.1.59"},
		{then: "mock-1", now: "mock-1", want: true},
		{then: "mock-1", now: "mock-2"},
	}
	for _, tc := range cases {
		if got := ResumesAcross(tc.then, tc.now); got != tc.want {
			t.Errorf("ResumesAcross(%q, %q) = %t, want %t", tc.then, tc.now, got, tc.want)
		}
	}
}
