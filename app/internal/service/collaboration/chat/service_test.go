package chat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

type preferenceStore map[string][]string

func (p preferenceStore) read(_ context.Context, role string, harness models.Harness) ([]string, error) {
	return slices.Clone(p[role+"/"+string(harness)]), nil
}

func TestChatLaunchResolvesRolePreferences(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	if launch, err := service.launch(context.Background(), models.HarnessClaude, "Developer"); err != nil ||
		len(launch.ExcludedSkills) != 0 || launch.Lean() || launch.Isolation != agent.IsolationStrict {
		t.Fatalf("without a store a role gets the NATIVE profile with the strict isolation and no exclusions: %+v %v", launch, err)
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

func TestChatReportsUnenforceableExclusionsInsteadOfRefusing(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	service.UsePreferences(preferenceStore{"Developer/CODEX": {"comfy"}}.read)
	launch, err := service.launch(context.Background(), models.HarnessCodex, "Developer")
	if err != nil {
		t.Fatalf("an exclusion Codex cannot enforce must not refuse the chat: %v", err)
	}
	if !slices.Equal(launch.UnenforcedSkills, []string{"comfy"}) || len(launch.ExcludedSkills) != 0 || launch.Fingerprint() != agent.LaunchNative {
		t.Fatalf("the exclusion must be recorded as not applied and change nothing in the session: %+v", launch)
	}
}

func TestChatRefusesUnenforceableExclusionsWhenTheOwnerRequiresThem(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	service.UsePreferences(preferenceStore{"Developer/CODEX": {"comfy"}}.read)
	service.UseLaunchSettings(func(context.Context) (agent.LaunchSettings, error) {
		return agent.LaunchSettings{RequireExclusions: true}, nil
	})
	if _, err := service.launch(context.Background(), models.HarnessCodex, "Developer"); !errors.Is(err, agent.ErrLaunchOverrideUnsupported) {
		t.Fatalf("a required exclusion Codex cannot enforce must refuse the chat: %v", err)
	}
	if launch, err := service.launch(context.Background(), models.HarnessClaude, "Developer"); err != nil || len(launch.ExcludedSkills) != 0 {
		t.Fatalf("Claude chat is unaffected by the policy: %+v %v", launch, err)
	}
}

func TestChatLaunchFollowsTheOwnersIsolationChoice(t *testing.T) {
	service := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	service.UseLaunchSettings(func(context.Context) (agent.LaunchSettings, error) {
		return agent.LaunchSettings{Isolation: agent.IsolationChoice{Mode: agent.IsolationNativeDefaults}}, nil
	})
	launch, err := service.launch(context.Background(), models.HarnessClaude, "Developer")
	if err != nil || launch.Isolation != "" || launch.Fingerprint() != agent.LaunchNative {
		t.Fatalf("native defaults must reach the chat launch: %+v %v", launch, err)
	}
	service.UseLaunchSettings(func(context.Context) (agent.LaunchSettings, error) {
		return agent.LaunchSettings{}, errors.New("database is locked")
	})
	if _, err := service.launch(context.Background(), models.HarnessClaude, "Developer"); err == nil {
		t.Fatal("an unreadable choice must not fall back to a guess")
	}
}

type scriptedACP struct {
	got     acpclient.Prompt
	err     error
	result  acpclient.Result
	answers []string
	replies []acpclient.DecisionAnswer
}

func (s *scriptedACP) RespondDecision(scope, id string, answer acpclient.DecisionAnswer) error {
	if id != "pending" {
		return acpclient.ErrApprovalNotPending
	}
	if answer.Action != acpclient.DecisionAccept && answer.Action != acpclient.DecisionDecline {
		return acpclient.ErrDecisionAnswer
	}
	s.answers = append(s.answers, scope+"/"+id+"/"+answer.Action)
	s.replies = append(s.replies, answer)
	return nil
}

func (s *scriptedACP) RespondPermission(scope, id, option string) error {
	if id != "pending" {
		return acpclient.ErrApprovalNotPending
	}
	if option != "allow" {
		return acpclient.ErrApprovalOption
	}
	s.answers = append(s.answers, scope+"/"+id+"/"+option)
	return nil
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

func TestOnlyALeadIsToldToPlanBeforeItCodes(t *testing.T) {
	lead := opening("Lead", true, "/knowledge")
	for _, want := range []string{"antra --help", "project documents", "antra documents create --type plan", "only then create its issues", "antra objective create", "--objective <key>",
		"needs a new revision", "antra guide lead-planning", "antra guide lead-orchestration"} {
		if !strings.Contains(lead, want) {
			t.Errorf("the Lead opening has no %q:\n%s", want, lead)
		}
	}
	// The practice lives in the on-demand guides; every Lead session pays
	// for the opening, so it stays short.
	if len(leadPlanning) > 700 {
		t.Errorf("the Lead planning opening is %d bytes, want at most 700", len(leadPlanning))
	}
	if developer := opening("Developer", true, "/knowledge"); strings.Contains(developer, "plan") {
		t.Fatalf("a Developer was told to plan: %s", developer)
	}
	if offline := opening("Lead", false, "/knowledge"); strings.Contains(offline, "antra documents") || !strings.Contains(offline, "/knowledge") {
		t.Fatalf("without the CLI the opening names CLI commands: %s", offline)
	}
}

func TestRunACPPassesTheConfiguredModel(t *testing.T) {
	pool := &scriptedACP{}
	service := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	result := service.runACP(context.Background(), acpclient.Prompt{Harness: "CODEX", Model: "gpt-5-codex"}, &chatStream{name: "CODEX"}, nil)
	if result.Error != "" || pool.got.Model != "gpt-5-codex" {
		t.Fatalf("model %q, error %q", pool.got.Model, result.Error)
	}
}

func TestRunACPExplainsWhyATurnStopped(t *testing.T) {
	prompt := acpclient.Prompt{Harness: "CODEX"}
	pool := &scriptedACP{}
	svc := New(Config{Timeout: time.Minute, Silence: 2 * time.Minute}, logr.Discard(), pool, knowledge.BuildKnowledgeContext).(*service)
	run := func(ctx context.Context, result acpclient.Result, err error) string {
		pool.result, pool.err = result, err
		return svc.runACP(ctx, prompt, &chatStream{name: "CODEX"}, nil).Error
	}
	cancelled := func(outcome string, option acp.PermissionOptionKind) acpclient.Result {
		return acpclient.Result{StopReason: "cancelled", Approval: acpclient.ApprovalSummary{Requested: 1, Last: &acpclient.PermissionResolution{Outcome: outcome, OptionKind: string(option)}}}
	}
	stopped := func(cause error) context.Context {
		ctx, cancel := context.WithCancelCause(t.Context())
		cancel(cause)
		return ctx
	}
	waiting := func(ctx context.Context) context.Context {
		return context.WithValue(ctx, watchdogKey{}, &watchdog{open: 1, done: true})
	}
	cases := []struct {
		name   string
		ctx    context.Context
		result acpclient.Result
		err    error
		want   string
		reject string
	}{
		{"completed", t.Context(), acpclient.Result{StopReason: "end_turn"}, nil, "", ""},
		{"unexplained cancellation", t.Context(), acpclient.Result{StopReason: "cancelled"}, nil, "did not report why", "approval"},
		{"declined", t.Context(), cancelled(acpclient.ApprovalSelected, acp.PermissionOptionKindRejectOnce), nil, "You declined", "did not report"},
		{"allowed then cancelled", t.Context(), cancelled(acpclient.ApprovalSelected, acp.PermissionOptionKindAllowOnce), nil, "did not report why", "declined"},
		{"timed out", t.Context(), cancelled(acpclient.ApprovalTimedOut, ""), nil, "No decision", ""},
		{"disconnected", t.Context(), cancelled(acpclient.ApprovalDisconnected, ""), nil, "disconnected", ""},
		{"unattended", t.Context(), cancelled(acpclient.ApprovalUnattended, ""), nil, "Working issue", ""},
		{"stopped while waiting", stopped(errStopped), cancelled(acpclient.ApprovalStopped, ""), nil, "Stopped while waiting", ""},
		{"stopped", stopped(errStopped), acpclient.Result{StopReason: "cancelled"}, nil, "at your request", "approval"},
		{"time limit", stopped(errTimeLimit), acpclient.Result{}, context.DeadlineExceeded, "time limit (1m0s) and was stopped. Send the message again", "approval"},
		{"time limit in a session", stopped(errTimeLimit), acpclient.Result{SessionID: "s1"}, context.DeadlineExceeded, "continue in the same session", "approval"},
		{"time limit while waiting", waiting(stopped(errTimeLimit)), acpclient.Result{SessionID: "s1"}, context.DeadlineExceeded, "while waiting for your approval and was stopped. Nothing was approved.", ""},
		{"silent", stopped(errSilent), acpclient.Result{SessionID: "s1"}, context.Canceled, "Codex sent nothing for 2m0s, so the turn was stopped. Send a message to continue in the same session.", "time limit"},
		{"closing", stopped(errClosing), acpclient.Result{SessionID: "s1"}, context.Canceled, "Antra closed while this turn was running", ""},
		{"caller cancelled", stopped(context.Canceled), acpclient.Result{}, context.Canceled, "cancelled or timed out", "approval"},
		{"sign in", t.Context(), acpclient.Result{}, &acp.RequestError{Code: -32000, Message: "Authentication required"}, "sign in again", ""},
		{"adapter error", t.Context(), acpclient.Result{}, &acp.RequestError{Code: -32603, Message: "tool crashed"}, "code -32603): tool crashed", ""},
		{"adapter exit", t.Context(), acpclient.Result{}, io.ErrClosedPipe, "exited unexpectedly", ""},
		{"opaque", t.Context(), acpclient.Result{}, errors.New("secret detail"), "verify the native login", "secret"},
		{"max tokens", t.Context(), acpclient.Result{StopReason: "max_tokens"}, nil, "token limit", ""},
	}
	for _, tc := range cases {
		got := run(tc.ctx, tc.result, tc.err)
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) || tc.reject != "" && strings.Contains(got, tc.reject) {
			t.Errorf("%s: %q", tc.name, got)
		}
	}
}

func TestATurnStopsWhenTheAgentGoesSilentButNotWhileWaitingForTheOwner(t *testing.T) {
	svc := New(Config{Timeout: time.Minute, Silence: 50 * time.Millisecond}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	ctx, end, err := svc.beginRun(t.Context(), api.ChatKey{Harness: "CODEX"})
	if err != nil {
		t.Fatal(err)
	}
	dog := watchdogFrom(ctx)
	dog.observe(acpclient.Update{Permission: &acpclient.PermissionRequest{ID: "p1"}})
	select {
	case <-ctx.Done():
		t.Fatalf("a turn waiting for the Owner was stopped: %v", context.Cause(ctx))
	case <-time.After(200 * time.Millisecond):
	}
	dog.observe(acpclient.Update{PermissionResolved: &acpclient.PermissionResolution{ID: "p1"}})
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), errSilent) {
			t.Fatalf("cause = %v", context.Cause(ctx))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a silent turn was not stopped")
	}
	end()
	if _, again, err := svc.beginRun(t.Context(), api.ChatKey{Harness: "CODEX"}); err != nil {
		t.Fatalf("the harness stayed busy after a silent turn: %v", err)
	} else {
		again()
	}
}

func TestTurnsRunPerConversationUnderAGlobalCap(t *testing.T) {
	svc := New(Config{Timeout: time.Minute, Concurrency: 2}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	first := api.ChatKey{AgentID: 1, ProjectID: 1, ConversationID: 10}
	second := api.ChatKey{AgentID: 1, ProjectID: 1, ConversationID: 11}
	third := api.ChatKey{AgentID: 2, ProjectID: 1, ConversationID: 12}
	ctx1, end1, err := svc.beginRun(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	ctx2, end2, err := svc.beginRun(t.Context(), second)
	if err != nil {
		t.Fatalf("a second conversation of the same agent was refused: %v", err)
	}
	if _, _, err := svc.beginRun(t.Context(), first); err == nil {
		t.Fatal("a second turn in one conversation was accepted")
	}
	if _, _, err := svc.beginRun(t.Context(), third); err == nil || !strings.Contains(err.Error(), "2 chats are running") {
		t.Fatalf("the turn over the cap = %v", err)
	}
	svc.StopChat(first)
	if !errors.Is(context.Cause(ctx1), errStopped) || ctx2.Err() != nil {
		t.Fatalf("stop reached first=%v second=%v", context.Cause(ctx1), ctx2.Err())
	}
	end1()
	_, end3, err := svc.beginRun(t.Context(), third)
	if err != nil {
		t.Fatalf("a turn was refused after one ended: %v", err)
	}
	end3()
	closed := make(chan error, 1)
	go func() { closed <- svc.Close() }()
	select {
	case <-ctx2.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not cancel the running turn")
	}
	if !errors.Is(context.Cause(ctx2), errClosing) {
		t.Fatalf("cause = %v", context.Cause(ctx2))
	}
	end2()
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
}

func TestStopPromptStopsOnlyTheHarnessConsole(t *testing.T) {
	svc := New(Config{Timeout: time.Minute}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	console, endConsole, err := svc.beginRun(t.Context(), api.ChatKey{Harness: models.HarnessCodex})
	if err != nil {
		t.Fatal(err)
	}
	defer endConsole()
	chat, endChat, err := svc.beginRun(t.Context(), api.ChatKey{AgentID: 1, ConversationID: 5})
	if err != nil {
		t.Fatalf("the console blocked a conversation: %v", err)
	}
	defer endChat()
	svc.StopPrompt(models.HarnessCodex)
	if console.Err() == nil || chat.Err() != nil {
		t.Fatalf("console=%v chat=%v", console.Err(), chat.Err())
	}
}

func TestRespondPermissionRoutesToTheConversationScope(t *testing.T) {
	pool := &scriptedACP{}
	svc := New(Config{}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	key := api.ChatKey{AgentID: 7, ProjectID: 3}
	if err := svc.RespondPermission(t.Context(), key, "pending", "allow"); err != nil {
		t.Fatal(err)
	}
	if len(pool.answers) != 1 || pool.answers[0] != approvalScope(key)+"/pending/allow" {
		t.Fatalf("answers %v", pool.answers)
	}
	if err := svc.RespondPermission(t.Context(), key, "gone", "allow"); err == nil || !strings.Contains(err.Error(), "no longer") {
		t.Fatalf("stale request: %v", err)
	}
	if err := svc.RespondPermission(t.Context(), key, "pending", "invented"); err == nil {
		t.Fatal("an option the adapter never offered was accepted")
	}
	if err := svc.RespondPermission(t.Context(), api.ChatKey{}, "pending", "allow"); err == nil {
		t.Fatal("a request without a conversation was accepted")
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

type startingACP struct{ scriptedACP }

func (s *startingACP) Run(ctx context.Context, req acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	onStart(acpclient.Start{SessionID: "session-7"})
	emit(acpclient.Update{Text: "hello"})
	return acpclient.Result{SessionID: "session-7", StopReason: "end_turn"}, nil
}

func TestTheSessionIDReachesTheMonitorBeforeTheTurnEnds(t *testing.T) {
	svc := New(Config{Timeout: time.Minute}, logr.Discard(), &startingACP{}, knowledge.BuildKnowledgeContext).(*service)
	var kinds []string
	stream := &chatStream{name: "CODEX", emit: func(kind, body string) {
		kinds = append(kinds, kind+"="+body)
	}}
	svc.runACP(t.Context(), acpclient.Prompt{Harness: "CODEX"}, stream, nil)
	session, text := slices.Index(kinds, "acp-session=session-7"), slices.Index(kinds, "text=hello")
	if session < 0 || text < 0 || session > text {
		t.Fatalf("events %q", kinds)
	}
}

type peakingACP struct{ scriptedACP }

func (p *peakingACP) Run(ctx context.Context, req acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	onStart(acpclient.Start{SessionID: "session-9"})
	emit(acpclient.Update{Usage: &acp.SessionUsageUpdate{Used: 1200, Size: 200000}})
	emit(acpclient.Update{Usage: &acp.SessionUsageUpdate{Used: 9800, Size: 200000}})
	emit(acpclient.Update{Usage: &acp.SessionUsageUpdate{Used: 3000, Size: 200000}})
	return acpclient.Result{SessionID: "session-9", StopReason: "end_turn", Context: &acpclient.ContextUsage{Used: 3100, Size: 200000}}, nil
}

func TestThePeakContextIsTheLargestReportedDuringTheTurn(t *testing.T) {
	svc := New(Config{Timeout: time.Minute}, logr.Discard(), &peakingACP{}, knowledge.BuildKnowledgeContext).(*service)
	result := svc.runACP(t.Context(), acpclient.Prompt{Harness: "CLAUDE"}, &chatStream{name: "CLAUDE"}, nil)
	if result.PeakContextTokens != 9800 {
		t.Fatalf("peak = %d", result.PeakContextTokens)
	}
	run := messageRun(runResult{ChatResult: result, harness: models.HarnessClaude}, false)
	if run == nil || run.PeakContext != 9800 || run.ContextUsed != 3100 || run.ContextSize != 200000 || run.SessionID != "session-9" {
		t.Fatalf("run = %+v", run)
	}
	if usage, _ := reportedUsage(runResult{harness: models.HarnessClaude, ChatResult: api.ChatResult{PeakContextTokens: 9800}}); usage != nil {
		t.Fatalf("a peak alone is not reported usage: %+v", usage)
	}
}

// confirmingACP is an ACP that can ask the Owner; it records where.
type confirmingACP struct {
	scriptedACP
	scope string
	err   error
}

func (c *confirmingACP) Confirm(_ context.Context, scope, _, _ string) (acpclient.DecisionResolution, error) {
	c.scope = scope
	return acpclient.DecisionResolution{ID: "c1", Outcome: acpclient.ApprovalSelected, Action: acpclient.DecisionAccept}, c.err
}

func TestAConfirmationIsAskedInTheConversationOfItsKey(t *testing.T) {
	ctx, key := context.Background(), api.ChatKey{AgentID: 7, ProjectID: 3, ConversationID: 42}
	acp := &confirmingACP{}
	h := &service{log: logr.Discard(), acp: acp}
	if got, err := h.Confirm(ctx, key, "t", "m"); err != nil || !got.Approved() || acp.scope != approvalScope(key) {
		t.Fatalf("confirm = %+v, %v in %q", got, err, acp.scope)
	}
	acp.err = acpclient.ErrNoLiveTurn
	if got, err := h.Confirm(ctx, key, "t", "m"); !errors.Is(err, errNoLiveTurn) || got.Approved() {
		t.Fatalf("without a turn = %+v, %v", got, err)
	}
	h.acp = &scriptedACP{}
	if got, err := h.Confirm(ctx, key, "t", "m"); !errors.Is(err, errNoLiveTurn) || got.Approved() {
		t.Fatalf("an ACP that cannot ask = %+v, %v", got, err)
	}
}
