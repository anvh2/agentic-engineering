// Package scenario drives AgentMock through realistic multi-agent workflows.
// A scenario is a reusable JSON fixture of simulated agent behaviour; the
// engine replays it through the production workflow, context builder,
// collaboration tools and event pipeline, and before acting it checks the
// context the application actually delivered. Nothing here runs a model, and
// every artifact is simulated: decision summaries are authored rationale, never
// provider reasoning.
package scenario

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// TextExpect lists substrings that must, and must not, appear in a context part.
type TextExpect struct {
	Must    []string `json:"must,omitempty"`
	MustNot []string `json:"mustNot,omitempty"`
}

// Expect is what one simulated turn requires from its delivered context.
type Expect struct {
	// Bootstrap is "sent" for a new native session and "reused" for a resumed one.
	Bootstrap    string     `json:"bootstrap,omitempty"`
	Instructions TextExpect `json:"instructions,omitempty"`
	Prompt       TextExpect `json:"prompt,omitempty"`
	// Description expectations are substrings of the requirements pulled with get_objective.
	Description []string `json:"description,omitempty"`
	// Messages constrain the unread messages pulled with read_messages.
	Messages TextExpect `json:"messages,omitempty"`
	// Discoverable and NotDiscoverable are knowledge document ids in the
	// on-demand index the agent was shown.
	Discoverable    []string `json:"discoverable,omitempty"`
	NotDiscoverable []string `json:"notDiscoverable,omitempty"`
	// Evidence names workspace files ("<repo index>/<name>") that must exist.
	Evidence []string `json:"evidence,omitempty"`
	// Budgets are efficiency ceilings; zero means unchecked.
	MaxPromptBytes      int `json:"maxPromptBytes,omitempty"`
	MaxInstructionBytes int `json:"maxInstructionBytes,omitempty"`
	MaxMessageBytes     int `json:"maxMessageBytes,omitempty"`
}

// Observed is the context a turn actually received. Every field is read from
// the delivered turn or from the application's own tools, never from the fixture.
type Observed struct {
	NewSession   bool
	Instructions string
	Prompt       string
	Description  string
	Messages     []string
	// Present lists the Evidence paths that exist in the turn's worktrees.
	Present []string
}

// Violation kinds. Missing context is fatal: the simulated agent cannot do its
// job and says so. Efficiency violations are recorded and asserted by tests.
const (
	MissingContext  = "missing_context"
	DuplicateBoot   = "duplicate_bootstrap"
	ForbiddenText   = "forbidden_context"
	Irrelevant      = "irrelevant_knowledge"
	OversizedPrompt = "oversized_context"
)

// Violation is one failed expectation.
type Violation struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

// Fatal reports whether the simulated agent must refuse to proceed.
func (v Violation) Fatal() bool { return v.Kind == MissingContext }

func (v Violation) String() string { return v.Kind + ": " + v.Detail }

// Check evaluates the expectations against what was delivered. It is a pure
// function, so the same rules prove context quality in the workflow and
// detect injected defects in negative controls.
func Check(expect Expect, got Observed) []Violation {
	var out []Violation
	add := func(kind, format string, args ...any) {
		out = append(out, Violation{kind, fmt.Sprintf(format, args...)})
	}
	switch expect.Bootstrap {
	case "sent":
		if got.Instructions == "" {
			add(MissingContext, "a new session received no bootstrap instructions")
		}
	case "reused":
		if got.Instructions != "" {
			add(DuplicateBoot, "a resumed compatible session was sent the bootstrap again (%d bytes)", len(got.Instructions))
		}
	}
	if strings.Count(got.Instructions+"\n"+got.Prompt, "You are ") > 1 {
		add(DuplicateBoot, "the role introduction appears more than once in one turn")
	}
	text := func(name, body string, e TextExpect) {
		for _, want := range e.Must {
			if !strings.Contains(body, want) {
				add(MissingContext, "%s lacks required %q", name, want)
			}
		}
		for _, banned := range e.MustNot {
			if strings.Contains(body, banned) {
				add(ForbiddenText, "%s contains %q", name, banned)
			}
		}
	}
	text("instructions", got.Instructions, expect.Instructions)
	text("prompt", got.Prompt, expect.Prompt)
	text("messages", strings.Join(got.Messages, "\n"), expect.Messages)
	for _, want := range expect.Description {
		if !strings.Contains(got.Description, want) {
			add(MissingContext, "issue description lacks %q", want)
		}
	}
	index := got.Instructions + "\n" + got.Prompt
	for _, id := range expect.Discoverable {
		if !strings.Contains(index, "- "+id+" |") {
			add(MissingContext, "knowledge %q is not discoverable in the index", id)
		}
	}
	for _, id := range expect.NotDiscoverable {
		if strings.Contains(index, "- "+id+" |") {
			add(Irrelevant, "knowledge %q was offered but is unrelated to the task", id)
		}
	}
	have := map[string]bool{}
	for _, path := range got.Present {
		have[path] = true
	}
	for _, path := range expect.Evidence {
		if !have[path] {
			add(MissingContext, "implementation evidence %q is not in the worktree", path)
		}
	}
	if n := expect.MaxPromptBytes; n > 0 && len(got.Prompt) > n {
		add(OversizedPrompt, "phase prompt is %d bytes, ceiling %d", len(got.Prompt), n)
	}
	if n := expect.MaxInstructionBytes; n > 0 && len(got.Instructions) > n {
		add(OversizedPrompt, "bootstrap is %d bytes, ceiling %d", len(got.Instructions), n)
	}
	if n := expect.MaxMessageBytes; n > 0 {
		total := 0
		for _, m := range got.Messages {
			total += len(m)
		}
		if total > n {
			add(OversizedPrompt, "pulled messages are %d bytes, ceiling %d", total, n)
		}
	}
	return out
}

// Fingerprint identifies a delivered context without storing it.
func Fingerprint(o Observed) string {
	sum := sha256.Sum256([]byte(o.Instructions + "\x00" + o.Prompt))
	return hex.EncodeToString(sum[:16])
}

// Fatal returns the violations that stop the turn.
func Fatal(violations []Violation) []Violation {
	var out []Violation
	for _, v := range violations {
		if v.Fatal() {
			out = append(out, v)
		}
	}
	return out
}
