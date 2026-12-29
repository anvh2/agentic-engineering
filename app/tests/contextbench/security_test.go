package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/repository"
)

// Every secret format Antra knows is in a document, an accepted handoff and
// the file names of a worktree. None may reach an agent.
func TestNoKnownSecretFormatReachesAnAgent(t *testing.T) {
	f := newTestFixture(t)
	turn := memory.NewTurns(memory.New(f.db, logr.Discard()), 0).Execution(f.projectIDs["PORT"], 0, nil)
	answers := map[string]string{}
	for _, query := range f.queries {
		if query.Project != "PORT" {
			continue
		}
		body, err := turn.Search(t.Context(), api.TurnSearch{Query: query.Text, Limit: api.MaxTurnHits, Drafts: true})
		if err != nil {
			t.Fatal(err)
		}
		answers["search "+query.ID] = string(body)
	}
	for _, ref := range []string{"PORT-DOC-12@r1", "PORT-102@x2"} {
		body, err := turn.Read(t.Context(), api.TurnRead{Ref: ref})
		if err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
		var text api.TextAnswer
		if err := json.Unmarshal(body, &text); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), "redacted") {
			t.Errorf("%s does not say that text was taken out: %s", ref, body)
		}
		answers["read "+ref] = string(body)
	}
	for name, dir := range f.worktrees {
		result, err := repository.ReadMap(t.Context(), repository.MapRequest{Dirs: []string{dir}, Depth: 3, MaxBytes: 32 << 10})
		if err != nil {
			t.Fatal(err)
		}
		answers["map "+name] = result.Encode(false) + result.Encode(true)
	}
	for from, answer := range answers {
		for i, secret := range secretSamples() {
			if strings.Contains(answer, secret) {
				t.Errorf("%s shows sample %d", from, i)
			}
		}
	}
}
