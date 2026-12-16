package chat

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

type preferenceStore map[string][]string

func (p preferenceStore) read(_ context.Context, role string, harness models.Harness) ([]string, error) {
	return slices.Clone(p[role+"/"+string(harness)]), nil
}

func TestChatLaunchResolvesRolePreferences(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	if launch, err := service.launch(context.Background(), models.HarnessClaude, "Developer"); err != nil || launch.Fingerprint() != agent.LaunchNative {
		t.Fatalf("without a store every native default is inherited: %+v %v", launch, err)
	}
	service.UsePreferences(preferenceStore{"Developer/CLAUDE": {"comfy", "ui-ux-pro-max"}}.read)
	launch, err := service.launch(context.Background(), models.HarnessClaude, "Developer")
	want, _ := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: []string{"ui-ux-pro-max", "comfy"}})
	if err != nil || launch.Fingerprint() != want.Fingerprint() || len(launch.Native().SkillOverrides) != 2 || launch.Lean() {
		t.Fatalf("launch %+v, %v; want %+v", launch, err, want)
	}
	if other, err := service.launch(context.Background(), models.HarnessClaude, "Reviewer"); err != nil || len(other.ExcludedSkills) != 0 {
		t.Fatalf("another role inherited the exclusions: %+v %v", other, err)
	}
	service.UsePreferences(func(context.Context, string, models.Harness) ([]string, error) {
		return nil, errors.New("database is locked")
	})
	if _, err := service.launch(context.Background(), models.HarnessClaude, "Developer"); err == nil {
		t.Fatal("an unreadable preference must not be treated as none")
	}
}

func TestChatRefusesUnenforceableExclusions(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{Timeout: 5e9}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	service.UseHistory(&memoryHistory{})
	service.UsePreferences(preferenceStore{"Developer/CODEX": {"comfy"}}.read)
	result := service.RunAgentPrompt(context.Background(), api.ChatAgentPrompt{
		AgentID:   1,
		Harness:   "CODEX",
		Author:    "Dev",
		Text:      "hello",
		Knowledge: knowledgeapi.KnowledgeContextRequest{Role: "Developer"},
	}, api.ChatEvents{})
	if !strings.Contains(result.Error, "cannot enforce") || pool.got.Harness != "" {
		t.Fatalf("result %+v, adapter asked %+v", result, pool.got)
	}
}

type scriptedACP struct {
	got    acpclient.Prompt
	err    error
	result acpclient.Result
}

func (s *scriptedACP) Run(_ context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	s.got = req
	result := s.result
	if result.StopReason == "" {
		result.StopReason = "end_turn"
	}
	return result, s.err
}

func (s *scriptedACP) Close() error { return nil }

func TestRunACPPassesTheConfiguredModel(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "CODEX", Model: "gpt-5-codex"}, &chatStream{name: "CODEX"}, nil)
	if result.Error != "" || pool.got.Model != "gpt-5-codex" {
		t.Fatalf("model %q, error %q", pool.got.Model, result.Error)
	}
}

func TestRunACPDistinguishesApprovalDenialFromUnexplainedCancellation(t *testing.T) {
	prompt := acpclient.Prompt{Harness: "CODEX"}
	pool := &scriptedACP{result: acpclient.Result{StopReason: "cancelled"}}
	svc := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	run := func(ctx context.Context) string {
		return svc.runACP(ctx, prompt, &chatStream{name: "CODEX"}, nil).Error
	}
	if got := run(t.Context()); !strings.Contains(got, "did not report why") || strings.Contains(got, "approval") {
		t.Fatalf("unexplained cancellation: %q", got)
	}
	pool.result.PermissionBlocked = true
	if got := run(t.Context()); !strings.Contains(got, "requested approval") || !strings.Contains(got, "Working") {
		t.Fatalf("permission denial: %q", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := run(ctx); !strings.Contains(got, "cancelled or timed out") || strings.Contains(got, "approval") {
		t.Fatalf("caller cancellation: %q", got)
	}
	pool.result.StopReason = "end_turn"
	if got := run(t.Context()); got != "" {
		t.Fatalf("completed turn: %q", got)
	}
}

func TestRunACPReportsModelFailuresActionably(t *testing.T) {
	for _, cause := range []error{acpclient.ErrModelUnsupported, acpclient.ErrModelSelectionUnavailable, acpclient.ErrModelNotApplied} {
		modelErr := &acpclient.ModelError{
			Harness:   "CLAUDE",
			Requested: "gpt-9",
			Available: []string{"Sonnet", "Opus"},
			Err:       cause,
		}
		pool := &scriptedACP{err: fmt.Errorf("start session: %w", modelErr)}
		service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "CLAUDE", Model: "gpt-9"}, &chatStream{name: "CLAUDE"}, nil)
		for _, want := range []string{"gpt-9", cause.Error(), "Sonnet, Opus", "Default"} {
			if !strings.Contains(result.Error, want) {
				t.Errorf("%v: error %q lacks %q", cause, result.Error, want)
			}
		}
		if strings.Contains(result.Error, "installation") || strings.Contains(result.Error, "login") {
			t.Errorf("a model failure was reported as an installation or login problem: %q", result.Error)
		}
	}
}

func TestRunACPKeepsAdapterFailuresGeneric(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{err: errors.New("token sk-secret rejected")}, knowledge.BuildKnowledgeContext).(*service)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "CLAUDE", Model: "opus"}, &chatStream{name: "CLAUDE"}, nil)
	if !strings.Contains(result.Error, "ACP request failed") || strings.Contains(result.Error, "sk-secret") {
		t.Fatalf("error %q", result.Error)
	}
}

func TestRunACPClassifiesAdapterInstallationFailures(t *testing.T) {
	for kind, want := range map[acpadapter.Kind]string{
		acpadapter.KindNotInstalled: "Team › Harnesses",
		acpadapter.KindOffline:      "Check the connection",
		acpadapter.KindIncompatible: "Update the CLI",
		acpadapter.KindProtocol:     "ACP handshake",
	} {
		cause := acpadapter.NewError("CLAUDE", kind, errors.New("token sk-secret rejected"))
		service := New(Config{}, logr.Discard(), &scriptedACP{err: fmt.Errorf("start: %w", cause)}, knowledge.BuildKnowledgeContext).(*service)
		foreign := kind == acpadapter.KindProtocol || kind == acpadapter.KindStart
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "CLAUDE"}, &chatStream{name: "CLAUDE"}, nil)
		if !strings.Contains(result.Error, want) || (foreign && strings.Contains(result.Error, "sk-secret")) || strings.Contains(result.Error, "verify the native login") {
			t.Errorf("%s: error %q", kind, result.Error)
		}
	}
}

func TestNormalizedModel(t *testing.T) {
	for model, want := range map[string]string{"": "", " default ": "", "Default": "", "opus": "opus", " opus ": "opus"} {
		if got := normalizedModel(model); got != want {
			t.Errorf("normalizedModel(%q) = %q, want %q", model, got, want)
		}
	}
}

func TestChatNamesAnUnavailableWorkingFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{
		"deleted folder": filepath.Join(t.TempDir(), "deleted"),
		"not a folder":   file,
	} {
		t.Run(name, func(t *testing.T) {
			service := New(Config{Timeout: time.Minute}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
			params := runParams{ChatPrompt: api.ChatPrompt{Harness: "CLAUDE", Directory: dir, Text: "hello"}}
			result := service.runPrompt(context.Background(), params, nil)
			if !strings.Contains(result.Error, erp.WorkingFolderUnavailable.Error()) {
				t.Fatalf("error = %q, want the unavailable folder named", result.Error)
			}
			if strings.Contains(result.Error, dir) {
				t.Fatalf("error exposes the private path: %q", result.Error)
			}
		})
	}
}
