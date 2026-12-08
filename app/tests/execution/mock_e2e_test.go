package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	teamSvc "github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/memory"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
)

type mockHarness struct {
	mu       sync.Mutex
	resolved []string
}

func (m *mockHarness) resolve(_ context.Context, harness, model string) (agent.Binary, string, error) {
	m.mu.Lock()
	m.resolved = append(m.resolved, harness+":"+model)
	m.mu.Unlock()
	kind := agent.Claude
	if harness == teamSvc.HarnessCodex {
		kind = agent.Codex
	}
	return agent.Binary{Kind: kind, Path: "/mock/" + string(kind), Version: "mock-1.0.0"}, model, nil
}

func initGitRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet")
	git("add", ".")
	git("-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "init")
}

func createMockKnowledgePack(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	docDir := filepath.Join(root, "knowledge")
	if err := os.MkdirAll(docDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docDir, "ENGINEERING.md"), []byte("# Engineering DNA\nVerify everything."), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := map[string]any{
		"schemaVersion": 1,
		"id":            "engineering-knowledge",
		"version":       "1.0.0",
		"status":        "approved",
		"entries": []map[string]any{
			{
				"id":        "dna",
				"path":      "knowledge/ENGINEERING.md",
				"kind":      "engineering",
				"load":      "bootstrap",
				"status":    "approved",
				"roles":     []string{},
				"languages": []string{},
			},
		},
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// scriptableMockAdapter wraps agentmock.Adapter with a hook so each mock turn
// can perform real core MCP operations (update_task, send_message, submit_review)
// and filesystem edits in the assigned worktrees.
type scriptableMockAdapter struct {
	*agentmock.Adapter
	onRun func(ctx context.Context, spec agent.TurnSpec) error
}

func (s *scriptableMockAdapter) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	if s.onRun != nil {
		if err := s.onRun(ctx, spec); err != nil {
			return agent.TurnResult{}, err
		}
	}
	return s.Adapter.Run(ctx, spec, emit)
}

type mockRuntimeStore interface {
	store.TransactionalCoordination
	store.Executions
	issues.BoardStore
	teamSvc.Repository
	Roles(context.Context) (map[string]string, error)
	SaveRoles(context.Context, map[string]string, bool) error
	GlobalKnowledge(context.Context, string) (map[string]string, error)
	SaveGlobalKnowledge(context.Context, string, map[string]string, bool) error
	KnowledgeSource(context.Context) (map[string]string, error)
	SaveKnowledgeSource(context.Context, map[string]string, bool) error
	WriteExecutionEvents(context.Context, []store.ExecutionEvent) error
}

func TestAgentMockFullHappyPathAndContextBuilder(t *testing.T) {
	for _, backend := range []string{"sqlite", "memory"} {
		t.Run(backend, func(t *testing.T) {
			testAgentMockFullHappyPath(t, backend)
		})
	}
}

func testAgentMockFullHappyPath(t *testing.T, backend string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dir := t.TempDir()
	var coord mockRuntimeStore
	if backend == "memory" {
		coord = memory.New()
	} else {
		db, err := sqlite.OpenCoordination(ctx, filepath.Join(dir, "runtime.sqlite"), sqlite.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		}()
		coord = db
	}

	coreSvc := core.New(coord, logr.Discard())
	events, err := store.StartEventWriter(ctx, store.DefaultEventConfig(), coord.WriteExecutionEvents)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := events.Close(ctx); err != nil {
			t.Error(err)
		}
	}()

	// Seed SQLite configuration: roles, global knowledge (DOCUMENT + DRAFT), knowledge source, project, agents.
	if err := coord.SaveRoles(ctx, map[string]string{
		"Developer": "ROLE_DEV_RULE: Write clean Go code and run tests.",
		"Reviewer":  "ROLE_REV_RULE: Verify acceptance criteria independently.",
	}, false); err != nil {
		t.Fatal(err)
	}
	if err := coord.SaveGlobalKnowledge(ctx, "DOCUMENT", map[string]string{
		"Approved Principle": "GLOBAL_APPROVED_DOC: Evidence over assumptions.",
	}, false); err != nil {
		t.Fatal(err)
	}
	if err := coord.SaveGlobalKnowledge(ctx, "DRAFT", map[string]string{
		"Unpublished Draft": "SECRET_UNPUBLISHED_DRAFT: Must never be injected.",
	}, false); err != nil {
		t.Fatal(err)
	}

	knowledgeRoot := createMockKnowledgePack(t)
	if err := coord.SaveKnowledgeSource(ctx, map[string]string{
		"root": knowledgeRoot, "repository": "", "ref": "main", "manifest": "",
	}, false); err != nil {
		t.Fatal(err)
	}

	repo1 := filepath.Join(dir, "repo-primary")
	repo2 := filepath.Join(dir, "repo-secondary")
	initGitRepo(t, repo1, map[string]string{".gitignore": ".worktrees/\n", "hello.txt": "before\n"})
	initGitRepo(t, repo2, map[string]string{".gitignore": ".worktrees/\n", "lib.txt": "v1\n"})

	project := working.Project{
		ID:   "proj-e2e",
		Name: "E2E Project",
		Profile: working.ProjectProfile{
			Application:  "desktop",
			Instructions: "PROJECT_PROFILE_INSTR: Keep changes minimal.",
		},
		Repositories: []working.Repository{
			{ID: "repo-1", Name: "primary", Path: repo1},
			{ID: "repo-2", Name: "secondary", Path: repo2},
		},
		DefaultRepository: "repo-1",
	}
	if err := coord.SaveWorkingProjects(ctx, []working.Project{project}, false); err != nil {
		t.Fatal(err)
	}

	registry := teamSvc.NewRegistry(coord, logr.Discard())
	assignee := team.Profile{
		ID:       uuid.NewString(),
		Name:     "Dev Agent",
		Username: "dev",
		Role:     "Developer",
		Harness:  teamSvc.HarnessClaude,
		Model:    "mock-claude",
	}
	reviewer := team.Profile{
		ID:       uuid.NewString(),
		Name:     "Rev Agent",
		Username: "rev",
		Role:     "Reviewer",
		Harness:  teamSvc.HarnessCodex,
		Model:    "mock-codex",
	}
	if err := registry.Save(ctx, []team.Profile{assignee, reviewer}); err != nil {
		t.Fatal(err)
	}

	issue := working.Issue{
		ID:              uuid.NewString(),
		IssueKey:        "E2E",
		Project:         project.ID,
		Title:           "Update greeting in both repos",
		Description:     "Update hello.txt and lib.txt.",
		Criteria:        "Both files updated.",
		Assignee:        assignee.ID,
		Reviewer:        reviewer.ID,
		Priority:        working.High,
		Status:          working.Todo,
		WorkspacePolicy: working.Isolated,
		CommitPolicy:    working.NoCommits,
	}
	if err := coord.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}

	claudeBase := agentmock.NewClaude()
	codexBase := agentmock.NewCodex()

	inTokens := int64(150)
	outTokens := int64(50)
	cost := 0.0042
	codexBase.Queue(agentmock.Response{
		Events: []agent.Event{agentmock.CollaborationMCPEvent(1, "submit_review")},
		Result: agent.TurnResult{
			NativeSessionID: "codex-sess-1",
			FinalText:       "Approved after independent check.",
			Usage: []agent.Usage{{
				Provider:        agent.Codex,
				Model:           "mock-codex",
				UncachedInput:   &inTokens,
				Output:          &outTokens,
				CostUSDEstimate: &cost,
			}},
		},
	})

	claudeAdapter := &scriptableMockAdapter{
		Adapter: claudeBase,
		onRun: func(ctx context.Context, spec agent.TurnSpec) error {
			// Claude must return the session identity preassigned by the runtime.
			if spec.NewSessionID == "" {
				return errors.New("missing preassigned Claude session ID")
			}
			claudeBase.Queue(agentmock.Response{
				Events: []agent.Event{agentmock.CollaborationMCPEvent(1, "send_message")},
				Result: agent.TurnResult{
					NativeSessionID: spec.NewSessionID,
					FinalText:       "Implemented changes in both repositories.",
					Usage: []agent.Usage{{
						Provider:        agent.Claude,
						Model:           "mock-claude",
						UncachedInput:   &inTokens,
						Output:          &outTokens,
						CostUSDEstimate: &cost,
					}},
				},
			})

			// The first native turn starts after both context snapshots are captured.
			if err := coord.SaveRoles(ctx, map[string]string{
				"Developer": "MUTATED_MID_RUN_ROLE",
				"Reviewer":  "ROLE_REV_RULE: Verify acceptance criteria independently.",
			}, false); err != nil {
				return err
			}
			// Modify files in both linked worktrees (spec.Workdir and spec.AddDirs[0]).
			if err := os.WriteFile(filepath.Join(spec.Workdir, "hello.txt"), []byte("after\n"), 0o600); err != nil {
				return err
			}
			for _, extra := range spec.AddDirs {
				if _, err := os.Stat(filepath.Join(extra, "lib.txt")); err == nil {
					if err := os.WriteFile(filepath.Join(extra, "lib.txt"), []byte("v2\n"), 0o600); err != nil {
						return err
					}
				}
			}
			principal, err := coreSvc.Authenticate(ctx, spec.Token)
			if err != nil {
				return err
			}
			// The runtime claimed the task and names it with its revision in the
			// prompt, so the agent needs neither get_objective nor claim_task.
			task := submitStep.FindStringSubmatch(spec.Prompt)
			if task == nil {
				return fmt.Errorf("the prompt does not name the claimed task: %q", spec.Prompt)
			}
			revision, err := strconv.ParseInt(task[2], 10, 64)
			if err != nil {
				return err
			}
			if _, err := coreSvc.UpdateTask(ctx, principal, core.UpdateTaskInput{
				TaskID:           task[1],
				ExpectedRevision: revision,
				Status:           core.TaskSubmitted,
				Summary:          "Updated hello.txt and lib.txt; verified.",
			}); err != nil {
				return err
			}
			_, err = coreSvc.SendMessage(ctx, principal, core.SendMessageInput{
				To:             "rev",
				Body:           "Handoff: updated both repos.",
				IdempotencyKey: "handoff-1",
			})
			return err
		},
	}
	codexAdapter := &scriptableMockAdapter{
		Adapter: codexBase,
		onRun: func(ctx context.Context, spec agent.TurnSpec) error {
			principal, err := coreSvc.Authenticate(ctx, spec.Token)
			if err != nil {
				return err
			}
			for path, want := range map[string]string{
				filepath.Join(spec.Workdir, "hello.txt"):  "after\n",
				filepath.Join(spec.AddDirs[0], "lib.txt"): "v2\n",
			} {
				got, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if string(got) != want {
					return errors.New("review workspace does not contain the expected implementation")
				}
			}
			_, err = coreSvc.SubmitReview(ctx, principal, core.SubmitReviewInput{
				Verdict:      core.VerdictApproved,
				Summary:      "Verified changes in both repositories.",
				Verification: `[{"id":"AC-1","status":"PASSED","evidence":"Read hello.txt (after) and lib.txt (v2) in the independent review worktrees."}]`,
			})
			return err
		},
	}

	runner, err := collaboration.Start(ctx, collaboration.Config{
		Service:     coreSvc,
		MCPURL:      "http://127.0.0.1:0/mcp",
		EvidenceDir: filepath.Join(dir, "evidence"),
		Adapters:    []collaboration.Adapter{claudeAdapter, codexAdapter},
		Log:         logr.Discard(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	mh := &mockHarness{}
	svc, err := issues.New(ctx, issues.Config{
		Turns:       runner,
		Store:       coreSvc,
		Board:       coord,
		Durable:     coord,
		Events:      events,
		Agents:      registry,
		Context:     issues.NewContextBuilder(coord),
		Knowledge:   issues.LoadAgentKnowledge,
		Harness:     mh.resolve,
		EvidenceDir: filepath.Join(dir, "evidence"),
		Log:         logr.Discard(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := svc.Close(ctx); err != nil && !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()

	// 1. PreviewExecutionContext must be read-only and match runtime ContextBuilder.
	preview, err := svc.PreviewExecutionContext(ctx, assignee.ID, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview.EffectiveInstructions, "ROLE_DEV_RULE") {
		t.Errorf("preview missing role instructions: %s", preview.EffectiveInstructions)
	}
	if !strings.Contains(preview.EffectiveInstructions, "GLOBAL_APPROVED_DOC") {
		t.Errorf("preview missing approved global knowledge: %s", preview.EffectiveInstructions)
	}
	if strings.Contains(preview.EffectiveInstructions, "SECRET_UNPUBLISHED_DRAFT") {
		t.Fatal("preview injected unpublished DRAFT")
	}
	if !strings.Contains(preview.EffectiveInstructions, "PROJECT_PROFILE_INSTR") {
		t.Errorf("preview missing project profile instructions: %s", preview.EffectiveInstructions)
	}
	if claudeBase.Calls() != 0 || codexBase.Calls() != 0 {
		t.Fatal("PreviewExecutionContext must not invoke any agent")
	}

	// 2. Start execution and wait for PhaseInReview.
	if _, err := svc.Start(ctx, issues.StartRequest{IssueID: issue.ID}); err != nil {
		t.Fatal(err)
	}

	var view issues.Execution
	for {
		view, err = svc.Get(ctx, issue.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !view.Active && view.Phase != issues.PhasePreparing {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for review phase; last=%+v", view)
		case <-time.After(25 * time.Millisecond):
		}
	}
	if view.Phase != issues.PhaseInReview {
		t.Fatalf("expected IN_REVIEW, got %s (error=%s); execution=%+v", view.Phase, view.Error, view)
	}

	// 3. Verify AgentMock captured instructions for BOTH Claude and Codex.
	if claudeBase.Calls() != 1 || codexBase.Calls() != 1 {
		t.Fatalf("expected 1 Claude + 1 Codex turn, got %d + %d", claudeBase.Calls(), codexBase.Calls())
	}
	claudeSpec := claudeBase.LastSpec()
	codexSpec := codexBase.LastSpec()
	for name, instr := range map[string]string{"claude": claudeSpec.Instructions, "codex": codexSpec.Instructions} {
		if !strings.Contains(instr, "GLOBAL_APPROVED_DOC") {
			t.Errorf("%s instructions missing global knowledge", name)
		}
		if !strings.Contains(instr, "PROJECT_PROFILE_INSTR") {
			t.Errorf("%s instructions missing project config", name)
		}
		if strings.Contains(instr, "SECRET_UNPUBLISHED_DRAFT") {
			t.Errorf("%s instructions injected unpublished DRAFT!", name)
		}
	}
	if !strings.Contains(claudeSpec.Instructions, "ROLE_DEV_RULE") {
		t.Error("assignee instructions missing Developer role")
	}
	if !strings.Contains(codexSpec.Instructions, "ROLE_REV_RULE") {
		t.Error("reviewer instructions missing Reviewer role")
	}

	// 4. Director accepts -> Accepted + Issue Done.
	accepted, err := svc.Accept(ctx, issue.ID, "Looks great")
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Phase != issues.PhaseAccepted {
		t.Fatalf("expected ACCEPTED, got %s", accepted.Phase)
	}
	boardIssue, err := coord.WorkingIssue(ctx, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if boardIssue.Status != working.Done {
		t.Fatalf("expected working issue DONE, got %s", boardIssue.Status)
	}
}

// submitStep reads the task and revision an assignee prompt tells the agent to submit.
var submitStep = regexp.MustCompile(`update_task for task "([^"]+)" with expected_revision (\d+)`)
