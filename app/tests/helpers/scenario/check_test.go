package scenario

import (
	"strings"
	"testing"
)

// good is a context that satisfies every expectation below.
func good() (Expect, Observed) {
	expect := Expect{
		Bootstrap: "sent",
		Instructions: TextExpect{
			Must:    []string{"Never log secrets", "Verify everything"},
			MustNot: []string{"UI skill body"},
		},
		Prompt:              TextExpect{Must: []string{"Implement the issue now"}},
		Description:         []string{"Both files are updated"},
		Messages:            TextExpect{Must: []string{"lower case greeting"}},
		Discoverable:        []string{"go-standards"},
		NotDiscoverable:     []string{"ui-skill"},
		Evidence:            []string{"0/hello.txt"},
		MaxPromptBytes:      400,
		MaxInstructionBytes: 400,
		MaxMessageBytes:     200,
	}
	return expect, Observed{
		NewSession:   true,
		Instructions: "You are Dev. Never log secrets. Verify everything.\n- go-standards | standards | go | approved | knowledge/go.md",
		Prompt:       "Implement the issue now.",
		Description:  "Both files are updated.",
		Messages:     []string{"Change it to the lower case greeting."},
		Present:      []string{"0/hello.txt"},
	}
}

func kinds(vs []Violation) map[string]int {
	out := map[string]int{}
	for _, v := range vs {
		out[v.Kind]++
	}
	return out
}

func TestACompleteContextHasNoViolations(t *testing.T) {
	expect, got := good()
	if vs := Check(expect, got); len(vs) != 0 {
		t.Fatalf("%v", vs)
	}
}

// Each case injects one context defect through the test seam. The assertions
// must catch it: a checker that passes defective context proves nothing.
func TestNegativeControlsAreDetected(t *testing.T) {
	cases := []struct {
		name   string
		defect func(*Observed)
		want   string
		fatal  bool
	}{
		{"missing acceptance criteria", func(o *Observed) { o.Description = "" }, MissingContext, true},
		{"missing mandatory security standard", func(o *Observed) { o.Instructions = strings.ReplaceAll(o.Instructions, "Never log secrets. ", "") }, MissingContext, true},
		{"missing review finding", func(o *Observed) { o.Messages = nil }, MissingContext, true},
		{"missing implementation evidence", func(o *Observed) { o.Present = nil }, MissingContext, true},
		{"no bootstrap on a new session", func(o *Observed) { o.Instructions = "" }, MissingContext, true},
		{"duplicate bootstrap", func(o *Observed) { o.Instructions += "\nYou are Dev again." }, DuplicateBoot, false},
		{"irrelevant knowledge injected", func(o *Observed) { o.Instructions += "\n- ui-skill | skills | ui | approved | knowledge/ui.md" }, Irrelevant, false},
		{"forbidden document body injected", func(o *Observed) { o.Instructions += "\nUI skill body" }, ForbiddenText, false},
		{"oversized prompt", func(o *Observed) { o.Prompt += strings.Repeat("x", 500) }, OversizedPrompt, false},
		{"oversized handoff", func(o *Observed) { o.Messages = []string{"lower case greeting " + strings.Repeat("h", 300)} }, OversizedPrompt, false},
		{"knowledge not discoverable", func(o *Observed) {
			o.Instructions = strings.Replace(o.Instructions, "- go-standards |", "- other |", 1)
		}, MissingContext, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expect, got := good()
			c.defect(&got)
			vs := Check(expect, got)
			if kinds(vs)[c.want] == 0 {
				t.Fatalf("defect not detected as %s: %v", c.want, vs)
			}
			if c.fatal && len(Fatal(vs)) == 0 {
				t.Fatalf("a missing required context must stop the turn: %v", vs)
			}
			if !c.fatal && len(Fatal(vs)) != 0 {
				t.Fatalf("an efficiency defect must be recorded without stopping the turn: %v", vs)
			}
		})
	}
}

func TestResumedSessionMustNotReceiveTheBootstrapAgain(t *testing.T) {
	_, got := good()
	got.NewSession = false
	if vs := Check(Expect{Bootstrap: "reused"}, got); kinds(vs)[DuplicateBoot] != 1 {
		t.Fatalf("a resumed session sent its bootstrap again must be flagged: %v", vs)
	}
	got.Instructions = ""
	if vs := Check(Expect{Bootstrap: "reused"}, got); len(vs) != 0 {
		t.Fatalf("a reused bootstrap is the correct behaviour: %v", vs)
	}
}

func TestStaleContextFingerprintIsDetectable(t *testing.T) {
	_, a := good()
	b := a
	if Fingerprint(a) != Fingerprint(b) {
		t.Fatal("identical context must share a fingerprint")
	}
	b.Prompt = "The independent reviewer requested changes."
	if Fingerprint(a) == Fingerprint(b) {
		t.Fatal("a different phase must change the fingerprint: an unchanged one means the context went stale")
	}
}

func TestEveryFixtureIsSimulatedAndWellFormed(t *testing.T) {
	for _, name := range []string{"round1-simple", "round2-revision", "round4-knowledge"} {
		sc, err := Load(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, turn := range sc.Turns {
			if turn.Decision == "" || len(turn.Decision) > 240 {
				t.Errorf("%s/%s: a decision summary is a short authored rationale, not a transcript", name, turn.ID)
			}
			if turn.Duty != "ASSIGNEE" && turn.Duty != "REVIEWER" {
				t.Errorf("%s/%s: unknown duty %q", name, turn.ID, turn.Duty)
			}
		}
	}
}
