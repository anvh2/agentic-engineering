//go:build agentmock

package mockisolation

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

func launchKnowledgePack(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"manifest.json":            `{"schemaVersion":1,"id":"engineering-knowledge","version":"1.0.0","status":"approved","entries":[{"id":"dna","path":"knowledge/ENGINEERING.md","kind":"engineering","load":"bootstrap","status":"approved","roles":[],"languages":[],"capabilities":[]}]}`,
		"knowledge/ENGINEERING.md": "# Engineering DNA\nVerify everything.",
	}
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "--quiet"}, {"add", "."}, {"-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "pack"}} {
		command := exec.Command("git", args...)
		command.Dir = root
		if out, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

type recordingPool struct{ got acpclient.Prompt }

func (p *recordingPool) Run(_ context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	p.got = req
	return acpclient.Result{StopReason: "end_turn"}, nil
}

func (*recordingPool) Close() error { return nil }

func (*recordingPool) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

func (*recordingPool) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

func TestChatLaunchMatchesWorkingForTheRole(t *testing.T) {
	pack := launchKnowledgePack(t)
	preferences := map[string][]string{}
	pool := &recordingPool{}
	service := chat.New(chat.Config{Timeout: 10 * time.Second, CacheDir: t.TempDir()}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	history, err := sqlite.OpenStore(context.Background(), filepath.Join(t.TempDir(), "chat.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := history.Close(); err != nil {
			t.Error(err)
		}
	})
	roleID, err := history.SaveRole(context.Background(), models.Role{Name: "Developer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	agentID, err := history.SaveAgent(context.Background(), models.Agent{
		Username: "dev",
		Name:     "Dev",
		RoleID:   roleID,
		Status:   models.AgentStatusActive,
		Harness:  models.HarnessClaude,
	})
	if err != nil {
		t.Fatal(err)
	}
	service.UseHistory(history)
	service.UsePreferences(func(_ context.Context, role string, harness models.Harness) ([]string, error) {
		return slices.Clone(preferences[role+"/"+string(harness)]), nil
	})
	ask := func(role string) {
		t.Helper()
		pool.got.Conversation = ""
		agentPrompt := chatapi.ChatAgentPrompt{
			Harness:    models.HarnessClaude,
			BinaryPath: "/mock/claude",
			AgentID:    agentID,
			Author:     "Dev",
			Text:       "hello",
			Knowledge: knowledgeapi.KnowledgeContextRequest{
				AgentID: strconv.FormatInt(agentID, 10),
				Root:    pack,
				Role:    role,
			},
		}
		result := service.RunAgentPrompt(context.Background(), agentPrompt, chatapi.ChatEvents{})
		if result.Error != "" {
			t.Fatalf("chat failed: %s", result.Error)
		}
	}

	ask("Developer")
	native := pool.got
	// A role without preferences gets the NATIVE profile under the strict
	// isolation every Claude session starts with (ADR-008 amendment).
	defaults, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{})
	if err != nil {
		t.Fatal(err)
	}
	if len(native.Launch.ExcludedSkills) != 0 || native.Launch.Fingerprint() != defaults.Fingerprint() ||
		native.Launch.Isolation != agent.IsolationStrict {
		t.Fatalf("native defaults changed: %+v", native.Launch)
	}
	ask("Developer")
	if pool.got.Conversation != native.Conversation {
		t.Fatal("an unchanged configuration must keep its session identity")
	}

	preferences["Developer/CLAUDE"] = []string{"comfy"}
	ask("Developer")
	working, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: []string{"comfy"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(pool.got.Launch.ExcludedSkills, working.ExcludedSkills) || pool.got.Launch.Fingerprint() != working.Fingerprint() {
		t.Fatalf("chat launch %+v differs from the role's working launch %+v", pool.got.Launch, working)
	}
	if pool.got.Conversation == native.Conversation {
		t.Fatal("a changed configuration must not resume the earlier session")
	}
}
