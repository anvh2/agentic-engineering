//go:build qarepro

package qa_test

import (
	"context"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/environment"
)

// QA-001 (same root cause, single repository): a sub-project the issue does
// not touch, here an example in another language, is fatal instead of a
// warning.
func TestQA001SubProjectWithMissingToolIsAWarning(t *testing.T) {
	repo := t.TempDir()
	writeTree(t, repo, map[string]string{
		"go.mod":                       "module example.com/api\n\ngo 1.22\n",
		"examples/rust-sdk/Cargo.toml": "[package]\nname = \"sdk\"\n",
	})
	tools := toolDir(t, map[string]string{"go": `echo "go version go1.26.0 linux/amd64"`})
	err := environment.Check(context.Background(), repo, tools, 5*time.Second)
	if err != nil {
		t.Fatalf("preflight failed for a Go repository because of examples/rust-sdk: %v", err)
	}
	if warnings := environment.Warnings(repo, tools); len(warnings) == 0 {
		t.Fatal("the missing cargo should still be reported as a warning")
	}
}

// QA-002: valid Node version constraints are rejected, so preflight blocks
// repositories that a Node 22 toolchain satisfies.
func TestQA002ValidNodeConstraintsAreAccepted(t *testing.T) {
	tools := toolDir(t, map[string]string{"node": `echo v22.14.0`, "npm": `exit 0`})
	cases := map[string]map[string]string{
		`engines ">= 18" (space after operator)`: {"package.json": `{"engines":{"node":">= 18"}}`},
		`engines "18 - 24" (hyphen range)`:       {"package.json": `{"engines":{"node":"18 - 24"}}`},
		`engines "*"`:                            {"package.json": `{"engines":{"node":"*"}}`},
		`engines ">=18.x"`:                       {"package.json": `{"engines":{"node":">=18.x"}}`},
		`.nvmrc "lts/*"`:                         {"package.json": `{}`, ".nvmrc": "lts/*\n"},
		`.nvmrc "lts/jod"`:                       {"package.json": `{}`, ".nvmrc": "lts/jod\n"},
		`.nvmrc "node"`:                          {"package.json": `{}`, ".nvmrc": "node\n"},
		`.node-version "22.14"`:                  {"package.json": `{}`, ".node-version": "22.14\n"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			writeTree(t, repo, files)
			if err := environment.Check(context.Background(), repo, tools, 5*time.Second); err != nil {
				t.Errorf("Node v22.14.0 satisfies %s but preflight failed: %v", name, err)
			}
		})
	}
}

// QA-016: a partial upper bound or tilde range rejects versions it allows.
// npm reads "<=24" as "<25.0.0", "18 - 24" as ">=18.0.0 <25.0.0" and "~22"
// as ">=22.0.0 <23.0.0"; checkNodeEngine compares them against 24.0.0 and
// a "22.." prefix instead.
func TestQA016PartialUpperBoundsAndTildeRanges(t *testing.T) {
	cases := map[string]string{
		`engines "<=24" with Node v24.5.0`:      `{"engines":{"node":"<=24"}}`,
		`engines ">=18 <=24" with Node v24.5.0`: `{"engines":{"node":">=18 <=24"}}`,
		`engines "~24" with Node v24.5.0`:       `{"engines":{"node":"~24"}}`,
		`engines "<=24.x" with Node v24.5.0`:    `{"engines":{"node":"<=24.x"}}`,
	}
	tools := toolDir(t, map[string]string{"node": `echo v24.5.0`, "npm": `exit 0`})
	for name, manifest := range cases {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			writeTree(t, repo, map[string]string{"package.json": manifest})
			if err := environment.Check(context.Background(), repo, tools, 5*time.Second); err != nil {
				t.Errorf("%s should pass preflight: %v", name, err)
			}
		})
	}
}
