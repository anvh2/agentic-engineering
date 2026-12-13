//go:build agentmock

package mockisolation

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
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

// recordingPool stands in for the ACP pool and keeps the last prompt.
type recordingPool struct{ got acpclient.Prompt }

func (p *recordingPool) Run(_ context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	p.got = req
	return acpclient.Result{StopReason: "end_turn"}, nil
}

func (*recordingPool) Close() error { return nil }

// Direct Chat launches an agent with exactly the skill exclusions a Working
// turn of its role gets, and a changed configuration starts a new native
// session instead of resuming one created with other skills.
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
	agentProfile := teamapi.Profile{
		ID:      "00000000-0000-4000-8000-000000000001",
		Name:    "Dev",
		Role:    "Developer",
		Harness: teammodel.HarnessClaude,
	}
	if err := history.SaveTeamAgents(context.Background(), []teamapi.Profile{agentProfile}); err != nil {
		t.Fatal(err)
	}
	service.UseHistory(history)
	service.UsePreferences(func(_ context.Context, role, harness string) ([]string, error) {
		return slices.Clone(preferences[role+"/"+harness]), nil
	})
	ask := func(role string) {
		t.Helper()
		pool.got.Conversation = ""
		agentPrompt := chatapi.AgentPrompt{
			Harness:    "CLAUDE",
			BinaryPath: "/mock/claude",
			Author:     "Dev",
			Text:       "hello",
			Knowledge: knowledgeapi.KnowledgeContextRequest{
				AgentID: "00000000-0000-4000-8000-000000000001",
				Root:    pack,
				Role:    role,
			},
		}
		result := service.RunAgentPrompt(context.Background(), agentPrompt, chatapi.Events{})
		if result.Error != "" {
			t.Fatalf("chat failed: %s", result.Error)
		}
	}

	ask("Developer")
	native := pool.got
	if len(native.Launch.ExcludedSkills) != 0 || native.Launch.Fingerprint() != agent.LaunchNative {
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
