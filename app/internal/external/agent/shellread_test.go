package agent

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestShellReadPathsAcceptsOnlyPlainReads(t *testing.T) {
	for command, want := range map[string][]string{
		`/bin/zsh -lc "sed -n '1,320p' /k/knowledge/a/B.md"`: {"/k/knowledge/a/B.md"},
		`/bin/zsh -lc 'cat /k/a.md /k/b.md'`:                 {"/k/a.md", "/k/b.md"},
		`head -n 40 /k/a.md`:                                 {"/k/a.md"},
		`tail -20 /k/a.md`:                                   {"/k/a.md"},
		`/bin/bash -c "nl -ba /k/a.md"`:                      {"/k/a.md"},
		`/bin/zsh -lc "sed -n '1,5p' 'dir with space/a.md'"`: {"dir with space/a.md"},
		`sed 's/a/b/' /k/a.md`:                               nil, // not print-only
		`sed -i -n '1p' /k/a.md`:                             nil, // in-place edit
		`cat /k/a.md | head`:                                 nil,
		`cat /k/a.md > /tmp/x`:                               nil,
		`cat $(ls /k)`:                                       nil,
		`rg -n pattern /k/a.md`:                              nil, // a search is not a read of the document
		`find /k -type f`:                                    nil,
		`ls -la /k`:                                          nil,
		`git diff a b`:                                       nil,
		`cat 'unterminated`:                                  nil,
		`/bin/zsh -lc "sed -n '1,5p'"`:                       nil, // no file operand
	} {
		if got := shellReadPaths(command); !reflect.DeepEqual(got, want) {
			t.Errorf("shellReadPaths(%q) = %v, want %v", command, got, want)
		}
	}
}

// The recorded AEP-08 Attempt 3 Codex review read four knowledge documents with
// sed -n; its first attempt used a path that does not exist and failed. Only
// the four successful reads are accesses; listing a directory or reading the
// repository's AGENTS.md is not.
func TestContextMeterCountsRecordedCodexKnowledgeReads(t *testing.T) {
	data, err := os.ReadFile("testdata/aep08-attempt3-codex-commands.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Commands []struct {
			ID       string `json:"id"`
			Command  string `json:"command"`
			ExitCode *int   `json:"exit_code"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	documents := map[string]string{
		"skills.code-review.SKILL.md":       "knowledge/skills/code-review/SKILL.md",
		"standards.code-review.STANDARD.md": "knowledge/standards/code-review/STANDARD.md",
		"standards.testing.STANDARD.md":     "knowledge/standards/testing/STANDARD.md",
		"standards.delivery.STANDARD.md":    "knowledge/standards/delivery/STANDARD.md",
		"standards.go.STANDARD.md":          "knowledge/standards/go/STANDARD.md",
	}
	var index strings.Builder
	for id, path := range documents {
		index.WriteString("- " + id + " | Title | kind | Description | approved | " + path + "\n")
	}
	meter := NewContextMeter(index.String())
	for _, c := range fixture.Commands {
		raw, _ := json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{
			"id": c.ID, "type": "command_execution", "command": c.Command, "exit_code": c.ExitCode, "status": "completed"}})
		meter.Observe(Event{Type: "item.completed", Raw: raw})
	}
	reads := meter.Reads()
	want := map[string]int{"skills.code-review.SKILL.md": 1, "standards.code-review.STANDARD.md": 1, "standards.testing.STANDARD.md": 1, "standards.delivery.STANDARD.md": 1}
	if !reflect.DeepEqual(reads, want) || meter.Metrics.KnowledgeReads != 4 || meter.Metrics.RepeatedKnowledgeReads != 0 {
		t.Fatalf("reads = %v, metrics = %+v", reads, meter.Metrics)
	}
	if meter.Metrics.NativeToolCalls != 24 {
		t.Fatalf("tool calls = %d, want the 24 recorded commands", meter.Metrics.NativeToolCalls)
	}
}
