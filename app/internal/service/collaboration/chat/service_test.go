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

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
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
		Harness:   "Codex",
		Author:    "Dev",
		Text:      "hello",
		Knowledge: knowledgeapi.KnowledgeContextRequest{AgentID: "agent-1", Role: "Developer"},
	}, chatapi.Events{})
	if !strings.Contains(result.Error, "cannot enforce") || pool.got.Harness != "" {
		t.Fatalf("result %+v, adapter asked %+v", result, pool.got)
	}
}

type scriptedACP struct {
	got acpclient.Prompt
	err error
}

func (s *scriptedACP) Run(_ context.Context, req acpclient.Prompt, _ func(acpclient.Update), _ func(acpclient.Start)) (acpclient.Result, error) {
	s.got = req
	return acpclient.Result{StopReason: "end_turn"}, s.err
}

func (s *scriptedACP) Close() error { return nil }

func TestRunACPPassesTheConfiguredModel(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Codex", Model: "gpt-5-codex"}, &chatStream{name: "Codex"}, nil)
	if result.Error != "" || pool.got.Model != "gpt-5-codex" {
		t.Fatalf("model %q, error %q", pool.got.Model, result.Error)
	}
}

func TestRunACPReportsModelFailuresActionably(t *testing.T) {
	for _, cause := range []error{acpclient.ErrModelUnsupported, acpclient.ErrModelSelectionUnavailable, acpclient.ErrModelNotApplied} {
		modelErr := &acpclient.ModelError{
			Harness:   "Claude",
			Requested: "gpt-9",
			Available: []string{"Sonnet", "Opus"},
			Err:       cause,
		}
		pool := &scriptedACP{err: fmt.Errorf("start session: %w", modelErr)}
		service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude", Model: "gpt-9"}, &chatStream{name: "Claude"}, nil)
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
	service := New(Config{}, logr.Discard(), &scriptedACP{err: errors.New("token sk-secret rejected")}, knowledge.BuildKnowledgeContext)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude", Model: "opus"}, &chatStream{name: "Claude"}, nil)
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
		cause := acpadapter.NewError("Claude", kind, errors.New("token sk-secret rejected"))
		service := New(Config{}, logr.Discard(), &scriptedACP{err: fmt.Errorf("start: %w", cause)}, knowledge.BuildKnowledgeContext)
		// Only process failures carry text from the adapter; the others are
		// written by the installer and name versions and hosts, not secrets.
		foreign := kind == acpadapter.KindProtocol || kind == acpadapter.KindStart
		result := service.runACP(context.Background(), acpclient.Prompt{Harness: "Claude"}, &chatStream{name: "Claude"}, nil)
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

// A project can outlive its repository folder. The owner must read that the
// folder is the problem, not the harness.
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
			service := New(Config{Timeout: time.Minute}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
			params := runParams{Prompt: chatapi.Prompt{Harness: "Claude", Directory: dir, Text: "hello"}}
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
