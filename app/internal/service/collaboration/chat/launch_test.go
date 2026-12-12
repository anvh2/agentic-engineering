package chat

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"
	"github.com/go-logr/logr"
)

// preferenceStore stands in for the role preference store Working turns
// read, keyed "role/HARNESS".
type preferenceStore map[string][]string

func (p preferenceStore) read(_ context.Context, role, harness string) ([]string, error) {
	return slices.Clone(p[role+"/"+harness]), nil
}

// Chat resolves an agent's launch from the same role preferences and
// agent.ResolveLaunch as a Working turn, under the NATIVE profile.
func TestChatLaunchResolvesRolePreferences(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext)
	if launch, err := service.launch(context.Background(), "Claude", "Developer"); err != nil || launch.Fingerprint() != agent.LaunchNative {
		t.Fatalf("without a store every native default is inherited: %+v %v", launch, err)
	}
	service.UsePreferences(preferenceStore{"Developer/CLAUDE": {"comfy", "ui-ux-pro-max"}}.read)
	launch, err := service.launch(context.Background(), "Claude", "Developer")
	want, _ := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: []string{"ui-ux-pro-max", "comfy"}})
	if err != nil || launch.Fingerprint() != want.Fingerprint() || len(launch.Native().SkillOverrides) != 2 || launch.Lean() {
		t.Fatalf("launch %+v, %v; want %+v", launch, err, want)
	}
	if other, err := service.launch(context.Background(), "Claude", "Reviewer"); err != nil || len(other.ExcludedSkills) != 0 {
		t.Fatalf("another role inherited the exclusions: %+v %v", other, err)
	}
	service.UsePreferences(func(context.Context, string, string) ([]string, error) { return nil, errors.New("database is locked") })
	if _, err := service.launch(context.Background(), "Claude", "Developer"); err == nil {
		t.Fatal("an unreadable preference must not be treated as none")
	}
}

// A Codex role with an exclusion is refused before anything runs: no
// knowledge is built and no adapter is asked.
func TestChatRefusesUnenforceableExclusions(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{Timeout: 5e9}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(&memoryHistory{})
	service.UsePreferences(preferenceStore{"Developer/CODEX": {"comfy"}}.read)
	result := service.RunAgentPrompt(context.Background(), chatapi.AgentPrompt{
		Harness: "Codex", Author: "Dev", Text: "hello",
		Knowledge: knowledgeapi.KnowledgeContextRequest{AgentID: "agent-1", Role: "Developer"},
	}, chatapi.Events{})
	if !strings.Contains(result.Error, "cannot enforce") || pool.got.Harness != "" {
		t.Fatalf("result %+v, adapter asked %+v", result, pool.got)
	}
}
