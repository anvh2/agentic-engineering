package acpclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"

	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

// layoutEnv selects the configuration options the fake adapter advertises:
// "" (Claude-like), "codex" (grouped model after other selectors), "competing"
// (look-alike selector first), "none" (no model selector), "silent" (accepts a
// selection without applying it) or "reject" (fails the selection).
const layoutEnv = "AE_TEST_ACP_LAYOUT"

func (a *fakeAdapter) NewSession(_ context.Context, request acp.NewSessionRequest) (acp.NewSessionResponse, error) {
	a.meta = encodeMeta(request.Meta)
	return acp.NewSessionResponse{SessionId: "fresh", ConfigOptions: a.options()}, nil
}

func (a *fakeAdapter) ResumeSession(_ context.Context, request acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error) {
	a.meta = encodeMeta(request.Meta)
	if a.mode == "failing" {
		return acp.ResumeSessionResponse{}, errors.New("no such session")
	}
	if os.Getenv(layoutEnv) == "bareresume" {
		return acp.ResumeSessionResponse{}, nil
	}
	return acp.ResumeSessionResponse{ConfigOptions: a.options()}, nil
}

func encodeMeta(meta map[string]any) string {
	if meta == nil {
		return ""
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return "unencodable"
	}
	return string(encoded)
}

func selectOption(id, name, current string, category *acp.SessionConfigOptionCategory, values ...string) acp.SessionConfigOption {
	var list acp.SessionConfigSelectOptionsUngrouped
	for _, value := range values {
		list = append(list, acp.SessionConfigSelectOption{
			Name:  strings.ToUpper(value[:1]) + value[1:],
			Value: acp.SessionConfigValueId(value),
		})
	}
	return acp.SessionConfigOption{
		Select: &acp.SessionConfigOptionSelect{
			Id:           acp.SessionConfigId(id),
			Name:         name,
			Category:     category,
			CurrentValue: acp.SessionConfigValueId(current),
			Options:      acp.SessionConfigSelectOptions{Ungrouped: &list},
		},
	}
}

func (a *fakeAdapter) options() []acp.SessionConfigOption {
	category := acp.SessionConfigOptionCategory("model")
	current := a.model
	switch os.Getenv(layoutEnv) {
	case "none":
		return []acp.SessionConfigOption{selectOption("mode", "Mode", "agentic", nil, "agentic")}
	case "codex":
		if current == "" {
			current = "gpt-5"
		}
		groups := acp.SessionConfigSelectOptionsGrouped{{
			Group: "codex",
			Name:  "Codex",
			Options: []acp.SessionConfigSelectOption{
				{Name: "GPT-5", Value: "gpt-5"}, {Name: "GPT-5 Codex", Value: "gpt-5-codex"},
			},
		}}
		model := selectOption("model", "Model", current, &category)
		model.Select.Options = acp.SessionConfigSelectOptions{Grouped: &groups}
		return []acp.SessionConfigOption{
			selectOption("mode", "Approval", "auto", nil, "auto"),
			selectOption("reasoning_effort", "Reasoning", "medium", nil, "low", "medium"),
			model,
		}
	}
	if current == "" {
		current = "sonnet"
	}
	if os.Getenv(layoutEnv) == "competing" {
		return []acp.SessionConfigOption{
			selectOption("model_mode", "Model mode", "fast", nil, "fast", "opus"),
			selectOption("mode", "Mode", "agentic", nil, "agentic"),
			selectOption("model", "Model", current, &category, "sonnet", "opus", "haiku"),
		}
	}
	return []acp.SessionConfigOption{
		selectOption("mode", "Mode", "agentic", nil, "agentic"),
		selectOption("model", "Model", current, &category, "sonnet", "opus", "haiku"),
	}
}

func (a *fakeAdapter) SetSessionConfigOption(_ context.Context, request acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error) {
	if request.ValueId == nil || request.ValueId.ConfigId != "model" {
		return acp.SetSessionConfigOptionResponse{}, errors.New("unexpected selector")
	}
	switch os.Getenv(layoutEnv) {
	case "reject":
		return acp.SetSessionConfigOptionResponse{}, errors.New("provider detail")
	case "silent":
		return acp.SetSessionConfigOptionResponse{ConfigOptions: a.options()}, nil
	}
	a.model = string(request.ValueId.Value)
	return acp.SetSessionConfigOptionResponse{ConfigOptions: a.options()}, nil
}

func fakeAdapterDir(t *testing.T, harness, layout string) string {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "claude-agent-acp"
	if harness == "Codex" {
		name = "codex-acp"
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\n%s=1 %s=supported %s=%s exec %q -test.run='^TestFakeACPAdapter$'\n",
		fakeAdapterEnv, resumeSupport, layoutEnv, layout, binary)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newTestPool(t *testing.T) *Pool {
	t.Helper()
	pool := New(time.Minute, logr.Discard())
	t.Cleanup(func() {
		if err := pool.Close(); err != nil {
			t.Error(err)
		}
	})
	return pool
}

func runModel(t *testing.T, pool *Pool, dir, harness, model, resume string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var text string
	turnPrompt := Prompt{
		Harness:         harness,
		NativePath:      filepath.Join(dir, strings.ToLower(harness)),
		Directory:       dir,
		Text:            "go",
		FollowUp:        "again",
		Conversation:    "chat",
		Model:           model,
		ResumeSessionID: resume,
	}
	_, err := pool.Run(ctx, turnPrompt, func(update Update) { text += update.Text }, nil)
	return text, err
}

func TestACPModelSelection(t *testing.T) {
	cases := []struct {
		name, harness, layout, model string
		want                         string
		absent                       string
		failure                      error
	}{
		{name: "claude explicit model", harness: "Claude", model: "opus", want: "|model=opus"},
		{name: "claude by display name", harness: "Claude", model: "Haiku", want: "|model=haiku"},
		{
			name:    "claude default keeps native configuration",
			harness: "Claude",
			model:   "Default",
			want:    "fresh|go",
			absent:  "model=",
		},
		{
			name:    "claude empty keeps native configuration",
			harness: "Claude",
			want:    "fresh|go",
			absent:  "model=",
		},
		{
			name:    "claude model already current",
			harness: "Claude",
			model:   "sonnet",
			want:    "fresh|go",
			absent:  "model=",
		},
		{
			name:    "codex explicit grouped model",
			harness: "Codex",
			layout:  "codex",
			model:   "gpt-5-codex",
			want:    "|model=gpt-5-codex",
		},
		{
			name:    "codex default",
			harness: "Codex",
			layout:  "codex",
			model:   "Default",
			want:    "fresh|go",
			absent:  "model=",
		},
		{
			name:    "competing selectors",
			harness: "Claude",
			layout:  "competing",
			model:   "opus",
			want:    "|model=opus",
		},
		{name: "unsupported claude model", harness: "Claude", model: "gpt-9", failure: ErrModelUnsupported},
		{
			name:    "unsupported codex model",
			harness: "Codex",
			layout:  "codex",
			model:   "opus",
			failure: ErrModelUnsupported,
		},
		{
			name:    "no model selector",
			harness: "Claude",
			layout:  "none",
			model:   "opus",
			failure: ErrModelSelectionUnavailable,
		},
		{
			name:    "selection not acknowledged",
			harness: "Claude",
			layout:  "silent",
			model:   "opus",
			failure: ErrModelNotApplied,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := fakeAdapterDir(t, tc.harness, tc.layout)
			text, err := runModel(t, newTestPool(t), dir, tc.harness, tc.model, "")
			if tc.failure != nil {
				var modelErr *ModelError
				if !errors.Is(err, tc.failure) || !errors.As(err, &modelErr) || modelErr.Harness != tc.harness {
					t.Fatalf("error = %v, want %v", err, tc.failure)
				}
				if tc.failure == ErrModelUnsupported && len(modelErr.Available) == 0 {
					t.Fatalf("no alternatives listed: %v", err)
				}
				if text != "" {
					t.Fatalf("the prompt was sent despite the failure: %q", text)
				}
				return
			}
			if err != nil || !strings.Contains(text, tc.want) || (tc.absent != "" && strings.Contains(text, tc.absent)) {
				t.Fatalf("text %q, error %v; want %q without %q", text, err, tc.want, tc.absent)
			}
		})
	}
}

func TestACPModelAdapterFailureIsNotAModelError(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "reject")
	_, err := runModel(t, newTestPool(t), dir, "Claude", "opus", "")
	var modelErr *ModelError
	if err == nil || errors.As(err, &modelErr) {
		t.Fatalf("an adapter failure must stay distinct from an unsupported model: %v", err)
	}
}

func TestACPModelAppliesToResumedSession(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "")
	text, err := runModel(t, newTestPool(t), dir, "Claude", "opus", "old")
	if err != nil || !strings.HasPrefix(text, "old|again") || !strings.Contains(text, "|model=opus") {
		t.Fatalf("resumed session: %q, %v", text, err)
	}
	if _, err := runModel(t, newTestPool(t), dir, "Claude", "gpt-9", "old"); !errors.Is(err, ErrModelUnsupported) {
		t.Fatalf("a resumed session must not fall back to another model: %v", err)
	}
}

func TestACPModelResumeWithoutOptionsStartsAVerifiedFreshSession(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "bareresume")
	text, err := runModel(t, newTestPool(t), dir, "Claude", "opus", "old")
	if err != nil || !strings.HasPrefix(text, "fresh|go") || !strings.Contains(text, "|model=opus") {
		t.Fatalf("a resume reply without options must lead to a fresh, verified session: %q, %v", text, err)
	}
	text, err = runModel(t, newTestPool(t), dir, "Claude", "Default", "old")
	if err != nil || !strings.HasPrefix(text, "old|again") {
		t.Fatalf("Default needs no selector and keeps the resumed session: %q, %v", text, err)
	}
}

func TestACPModelChangeStartsADifferentSession(t *testing.T) {
	dir := fakeAdapterDir(t, "Claude", "")
	pool := newTestPool(t)
	first, err := runModel(t, pool, dir, "Claude", "opus", "")
	if err != nil || !strings.Contains(first, "|model=opus") {
		t.Fatalf("first: %q, %v", first, err)
	}
	same, err := runModel(t, pool, dir, "Claude", "Opus", "")
	if err != nil || !strings.HasPrefix(same, "fresh|again") {
		t.Fatalf("an unchanged model must reuse the live session: %q, %v", same, err)
	}
	changed, err := runModel(t, pool, dir, "Claude", "haiku", "")
	if err != nil || !strings.HasPrefix(changed, "fresh|go") || !strings.Contains(changed, "|model=haiku") {
		t.Fatalf("a changed model must start a new session with full context: %q, %v", changed, err)
	}
	back, err := runModel(t, pool, dir, "Claude", "Default", "")
	if err != nil || strings.Contains(back, "model=") || !strings.HasPrefix(back, "fresh|go") {
		t.Fatalf("Default must start a session without the earlier model: %q, %v", back, err)
	}
}

// scriptResolver launches the fake adapter the way the managed installation
// does: by absolute path, with no help from PATH.
type scriptResolver struct {
	dir string
	err error
}

func (r scriptResolver) Resolve(_ context.Context, harness, _ string) (acpadapter.Launch, error) {
	if r.err != nil {
		return acpadapter.Launch{}, r.err
	}
	name := "claude-agent-acp"
	if harness == "Codex" {
		name = "codex-acp"
	}
	return acpadapter.Launch{Executable: filepath.Join(r.dir, name)}, nil
}

func TestManagedLaunchHonoursDefaultAndExplicitModels(t *testing.T) {
	cases := []struct{ harness, layout, model, want, absent string }{
		{"Claude", "", "opus", "|model=opus", ""},
		{"Claude", "", "Default", "fresh|go", "model="},
		{"Codex", "codex", "gpt-5-codex", "|model=gpt-5-codex", ""},
		{"Codex", "codex", "", "fresh|go", "model="},
	}
	for _, tc := range cases {
		dir := fakeAdapterDir(t, tc.harness, tc.layout)
		pool := newTestPool(t)
		pool.SetResolver(scriptResolver{dir: dir})
		t.Setenv("PATH", "/nonexistent") // the managed path must not need a global adapter
		text, err := runModel(t, pool, t.TempDir(), tc.harness, tc.model, "")
		if err != nil || !strings.Contains(text, tc.want) || (tc.absent != "" && strings.Contains(text, tc.absent)) {
			t.Errorf("%s %q: text %q, error %v", tc.harness, tc.model, text, err)
		}
	}
}

func TestManagedResolutionFailureIsReturnedClassified(t *testing.T) {
	want := acpadapter.NewError("Claude", acpadapter.KindOffline, errors.New("dial tcp"))
	pool := newTestPool(t)
	pool.SetResolver(scriptResolver{err: want})
	text, err := runModel(t, pool, t.TempDir(), "Claude", "opus", "")
	if ae, ok := acpadapter.As(err); !ok || ae.Kind != acpadapter.KindOffline || text != "" {
		t.Fatalf("text %q, error %v", text, err)
	}
}
