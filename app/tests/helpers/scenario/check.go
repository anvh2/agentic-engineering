package scenario

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type TextExpect struct {
	Must    []string `json:"must,omitempty"`
	MustNot []string `json:"mustNot,omitempty"`
}

type Expect struct {
	Bootstrap           string     `json:"bootstrap,omitempty"`
	Instructions        TextExpect `json:"instructions,omitempty"`
	Prompt              TextExpect `json:"prompt,omitempty"`
	Description         []string   `json:"description,omitempty"`
	Messages            TextExpect `json:"messages,omitempty"`
	Discoverable        []string   `json:"discoverable,omitempty"`
	NotDiscoverable     []string   `json:"notDiscoverable,omitempty"`
	Evidence            []string   `json:"evidence,omitempty"`
	MaxPromptBytes      int        `json:"maxPromptBytes,omitempty"`
	MaxInstructionBytes int        `json:"maxInstructionBytes,omitempty"`
	MaxMessageBytes     int        `json:"maxMessageBytes,omitempty"`
}

type Observed struct {
	NewSession   bool
	Instructions string
	Prompt       string
	Description  string
	Messages     []string
	Present      []string
}

const (
	MissingContext  = "missing_context"
	DuplicateBoot   = "duplicate_bootstrap"
	ForbiddenText   = "forbidden_context"
	Irrelevant      = "irrelevant_knowledge"
	OversizedPrompt = "oversized_context"
)

type Violation struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

func (v Violation) Fatal() bool { return v.Kind == MissingContext }

func (v Violation) String() string { return v.Kind + ": " + v.Detail }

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

func Fingerprint(o Observed) string {
	sum := sha256.Sum256([]byte(o.Instructions + "\x00" + o.Prompt))
	return hex.EncodeToString(sum[:16])
}

func Fatal(violations []Violation) []Violation {
	var out []Violation
	for _, v := range violations {
		if v.Fatal() {
			out = append(out, v)
		}
	}
	return out
}
