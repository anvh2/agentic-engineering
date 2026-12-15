//go:build nativeacceptance

package native_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/cmd"
	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

type task struct {
	Name        string
	Package     string
	Assignee    models.Harness
	Reviewer    models.Harness
	Title       string
	Description string
}

var tasks = []task{
	{
		Name: "T1", Package: "ratelimit", Assignee: models.HarnessClaude, Reviewer: models.HarnessCodex,
		Title: "Add a per-key rate limiter",
		Description: "Implement package ratelimit exactly as described in ratelimit/README.md (New, Allow, RetryAfter, Sweep and the three sentinel errors).\n\n" +
			"Acceptance criteria:\n" +
			"1. Every behaviour in ratelimit/README.md is implemented, including validation errors and the Sweep rule.\n" +
			"2. The limiter is safe for concurrent use and the tests prove it under the race detector.\n" +
			"3. Tests use the injected clock (no sleeping) and cover refill, burst cap, refused requests that take nothing, independent keys and Sweep.\n" +
			"4. gofmt, go vet ./... and go test -race ./... pass. No dependencies are added and no other package is changed.",
	},
	{
		Name: "T2", Package: "invoice", Assignee: models.HarnessCodex, Reviewer: models.HarnessClaude,
		Title: "Invoice totals do not match customer receipts",
		Description: "Customers report that invoice totals differ from their receipts:\n" +
			"- An order of exactly 10 units of one item does not get the bulk price.\n" +
			"- Invoices with a discount show more tax than the receipt.\n" +
			"- Some totals are a cent lower than the receipt.\n\n" +
			"Find the root causes in package invoice and fix them according to invoice/README.md.\n\n" +
			"Acceptance criteria:\n" +
			"1. Each reported symptom is explained by a root cause you identify in your handoff.\n" +
			"2. The behaviour matches invoice/README.md for every rule, including rounding.\n" +
			"3. Regression tests are added that fail on the old code and pass on the fix.\n" +
			"4. The public API is unchanged. gofmt, go vet ./... and go test -race ./... pass.",
	},
	{
		Name: "T3", Package: "report", Assignee: models.HarnessClaude, Reviewer: models.HarnessCodex,
		Title: "Split report.Render into focused units",
		Description: "report.Render parses, aggregates and formats in a single long function. Refactor package report so each concern is a separate, unit-testable function.\n\n" +
			"Acceptance criteria:\n" +
			"1. Render keeps its signature and produces byte-identical output and the same errors for every input; the existing tests pass unchanged.\n" +
			"2. Parsing, aggregation and rendering (text and JSON) are separate functions and no function is longer than 40 lines.\n" +
			"3. New unit tests cover each extracted unit directly, including malformed rows and tie ordering.\n" +
			"4. No behaviour change, no new dependency, no change outside package report. gofmt, go vet ./... and go test -race ./... pass.",
	},
	{
		Name: "T4", Package: "slug", Assignee: models.HarnessCodex, Reviewer: models.HarnessClaude,
		Title: "Implement slug generation with unique suffixes",
		Description: "Implement package slug exactly as described in slug/README.md (Make and Unique).\n\n" +
			"Acceptance criteria:\n" +
			"1. Every rule of slug/README.md holds, including accent folding, the character limit counted in characters, no trailing or doubled dashes, the untitled rule and idempotence of Make.\n" +
			"2. Unique never exceeds the limit with its suffix and never leaves a doubled or trailing dash.\n" +
			"3. Tests cover those rules with table-driven cases, including limit boundaries and non-Latin input.\n" +
			"4. Standard library only. gofmt, go vet ./... and go test -race ./... pass.",
	},
	{
		Name: "T5", Package: "inventory", Assignee: models.HarnessClaude, Reviewer: models.HarnessCodex,
		Title: "Build the inventory order pipeline",
		Description: "Implement the three stages of package inventory as described in inventory/README.md: parse.go, allocate.go and export.go, each with its own tests in parse_test.go, allocate_test.go and export_test.go. Work stage by stage in that order and keep each stage's tests green before starting the next.\n\n" +
			"Acceptance criteria:\n" +
			"1. Parse, Allocate and Export behave as described, including line numbers in parse errors, all-or-nothing orders, id ordering and the remaining-stock line.\n" +
			"2. Allocate never modifies its input map.\n" +
			"3. Each stage has table-driven tests for its edge cases and error paths.\n" +
			"4. A stage is not changed once finished unless a later stage proves it wrong. gofmt, go vet ./... and go test -race ./... pass; no dependencies.",
	},
}

type paths struct{ data, lab, hidden, knowledge, evidence string }

func environment(t *testing.T) paths {
	t.Helper()
	if os.Getenv("AE_QA_LIVE") != "1" {
		t.Skip("native acceptance needs AE_QA_LIVE=1")
	}
	p := paths{
		data:      os.Getenv("AE_QA_DATA"),
		lab:       os.Getenv("AE_QA_LAB"),
		hidden:    os.Getenv("AE_QA_HIDDEN"),
		knowledge: os.Getenv("AE_QA_KNOWLEDGE"),
		evidence:  os.Getenv("AE_QA_EVIDENCE"),
	}
	for name, value := range map[string]string{"AE_QA_DATA": p.data, "AE_QA_LAB": p.lab, "AE_QA_HIDDEN": p.hidden, "AE_QA_KNOWLEDGE": p.knowledge, "AE_QA_EVIDENCE": p.evidence} {
		if !filepath.IsAbs(value) {
			t.Fatalf("%s must be an absolute path", name)
		}
	}
	if config, err := os.UserConfigDir(); err == nil && strings.HasPrefix(p.data, filepath.Join(config, "agentic-engineering")) {
		t.Fatal("AE_QA_DATA must not be the application's own data directory")
	}
	if err := os.MkdirAll(p.evidence, 0o700); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(dir string, name string, args ...string) (string, error) {
	command := exec.Command(name, args...)
	command.Dir = dir
	out, err := command.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func seedFile(p paths) string { return filepath.Join(p.data, "qa-seed.json") }

func TestSeed(t *testing.T) {
	p := environment(t)
	if _, err := os.Stat(seedFile(p)); err == nil {
		t.Skip("the QA project is already seeded")
	}
	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(p.data, "collaboration.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	agents := map[string]int64{}
	member := func(name, username, role string, harness models.Harness) {
		roleID, err := db.SaveRole(ctx, models.Role{Name: role + " (" + string(harness) + ")", Instructions: "Act as the " + role + ".", Status: models.RoleStatusActive})
		if err != nil {
			t.Fatal(err)
		}
		id, err := db.SaveAgent(ctx, models.Agent{
			Name: name, Username: username, RoleID: roleID, Status: models.AgentStatusActive, Harness: harness, Model: "Default",
			Metadata: models.AgentMetadata{KnowledgeRoot: p.knowledge, Languages: []string{"go"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		agents[username] = id
	}
	member("Claude Developer", "claude-dev", "Developer", models.HarnessClaude)
	member("Codex Developer", "codex-dev", "Developer", models.HarnessCodex)
	member("Claude Reviewer", "claude-rev", "Reviewer", models.HarnessClaude)
	member("Codex Reviewer", "codex-rev", "Reviewer", models.HarnessCodex)
	projectID, err := db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Antra QA Lab", Key: "QA", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "antralab", LocalPath: p.lab}},
	})
	if err != nil {
		t.Fatal(err)
	}
	issues := map[string]int64{}
	prefix := map[models.Harness]string{models.HarnessClaude: "claude", models.HarnessCodex: "codex"}
	for _, spec := range tasks {
		assignee, reviewer := agents[prefix[spec.Assignee]+"-dev"], agents[prefix[spec.Reviewer]+"-rev"]
		id, err := db.CreateIssue(ctx, models.Issue{
			ProjectID: projectID, Title: spec.Title, Description: spec.Description, AssigneeID: &assignee, ReviewerID: &reviewer,
			Priority: models.IssuePriorityMedium, Status: models.IssueStatusTodo,
			WorkspacePolicy: models.WorkspacePolicyIsolated, CommitPolicy: models.CommitPolicyNoCommits,
		})
		if err != nil {
			t.Fatal(err)
		}
		issues[spec.Name] = id
	}
	raw, _ := json.MarshalIndent(issues, "", "  ")
	if err := os.WriteFile(seedFile(p), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func issueOf(t *testing.T, p paths, name string) int64 {
	t.Helper()
	raw, err := os.ReadFile(seedFile(p))
	if err != nil {
		t.Fatalf("run TestSeed first: %v", err)
	}
	var issues map[string]int64
	if err := json.Unmarshal(raw, &issues); err != nil {
		t.Fatal(err)
	}
	return issues[name]
}

type runtimeHandle struct {
	service workflow.Service
	stop    func()
}

func open(t *testing.T, ctx context.Context, p paths) runtimeHandle {
	t.Helper()
	t.Setenv("AE_DATA_DIR", p.data)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	service, _, _, stop, err := cmd.StartAcceptanceRuntime(ctx, cfg, logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	return runtimeHandle{service: service, stop: stop}
}

type timeline struct {
	At    string `json:"at"`
	Phase string `json:"phase"`
	Turns int    `json:"turns"`
	Note  string `json:"note,omitempty"`
}

func TestTask(t *testing.T) {
	p := environment(t)
	for _, spec := range tasks {
		if only := os.Getenv("AE_QA_TASK"); only != "" && only != spec.Name {
			continue
		}
		t.Run(spec.Name, func(t *testing.T) { execute(t, p, spec) })
	}
}

func execute(t *testing.T, p paths, spec task) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	issueID := issueOf(t, p, spec.Name)
	base, _ := run(p.lab, "git", "rev-parse", "HEAD")
	started := time.Now()
	var events []timeline
	mark := func(phase models.ExecutionPhase, turns int, note string) {
		if n := len(events); n > 0 && events[n-1].Phase == string(phase) && events[n-1].Turns == turns && note == "" {
			return
		}
		events = append(events, timeline{At: time.Since(started).Round(time.Second).String(), Phase: string(phase), Turns: turns, Note: note})
	}
	handle := open(t, ctx, p)
	defer func() { handle.stop() }()
	if _, err := handle.service.Start(ctx, executionapi.StartRequest{IssueID: issueID}); err != nil {
		t.Fatalf("start: %v", err)
	}
	restarted := false
	var final executionapi.Execution
	for settled := false; !settled; {
		select {
		case <-ctx.Done():
			t.Fatalf("task did not settle: %v", ctx.Err())
		case <-time.After(2 * time.Second):
		}
		view, err := handle.service.Get(ctx, issueID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		mark(view.Phase, len(view.Runs), "")
		if spec.Name == "T5" && !restarted && view.Active && len(view.Repositories) > 0 {
			source, err := os.ReadFile(filepath.Join(view.Repositories[0].AssigneeDir, "inventory", "parse.go"))
			if err != nil || !strings.Contains(string(source), "func Parse") {
				continue
			}
			mark(view.Phase, len(view.Runs), "application restart while the developer is working")
			handle.stop()
			handle = open(t, ctx, p)
			restarted = true
			after, err := handle.service.Get(ctx, issueID)
			if err != nil {
				t.Fatalf("get after restart: %v", err)
			}
			mark(after.Phase, len(after.Runs), fmt.Sprintf("after restart: active=%v cause=%s", after.Active, after.Metadata.Cause))
			if _, err := handle.service.Start(ctx, executionapi.StartRequest{IssueID: issueID}); err != nil {
				t.Fatalf("start after restart: %v", err)
			}
			mark(models.ExecutionPhaseRunning, len(after.Runs), "retry after restart")
			continue
		}
		if !view.Active {
			final, settled = view, true
		}
	}
	elapsed := time.Since(started)
	handle.stop()
	handle = runtimeHandle{stop: func() {}}

	evidence := map[string]any{
		"task": spec.Name, "package": spec.Package, "assignee": spec.Assignee, "reviewer": spec.Reviewer,
		"phase": final.Phase, "error": final.Metadata.Error, "attempt": final.Attempt, "elapsed": elapsed.Round(time.Second).String(),
		"timeline": events, "restarted": restarted, "metrics": final.Metrics, "runs": final.Runs, "commands": len(final.Commands),
	}
	if len(final.Repositories) > 0 {
		evidence["worktree"] = final.Repositories[0].AssigneeDir
		evidence["independent"] = verify(t, p, spec, final.Repositories[0].AssigneeDir)
	}
	canonical, _ := run(p.lab, "git", "status", "--porcelain")
	head, _ := run(p.lab, "git", "rev-parse", "HEAD")
	evidence["canonical_clean"] = canonical == "" && head == base
	evidence["conversation"] = conversation(p, issueID)
	raw, _ := json.MarshalIndent(evidence, "", "  ")
	if err := os.WriteFile(filepath.Join(p.evidence, spec.Name+"-"+time.Now().Format("150405")+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if final.Phase != models.ExecutionPhaseInReview {
		t.Fatalf("%s ended in %s: %s", spec.Name, final.Phase, final.Metadata.Error)
	}
	if canonical != "" || head != base {
		t.Fatalf("the canonical repository changed: head=%s status=%q", head, canonical)
	}
}

func verify(t *testing.T, p paths, spec task, worktree string) map[string]string {
	t.Helper()
	result := map[string]string{}
	copyDir := filepath.Join(t.TempDir(), "lab")
	if out, err := exec.Command("cp", "-R", worktree, copyDir).CombinedOutput(); err != nil {
		result["copy"] = string(out)
		return result
	}
	if hidden, err := os.ReadFile(filepath.Join(p.hidden, spec.Package, "hidden_test.go")); err == nil {
		_ = os.WriteFile(filepath.Join(copyDir, spec.Package, "zz_hidden_test.go"), hidden, 0o600)
	}
	step := func(name string, args ...string) {
		out, err := run(copyDir, args[0], args[1:]...)
		status := "PASS"
		if err != nil {
			status = "FAIL"
		}
		result[name] = status + "\n" + truncate(out, 1500)
	}
	step("gofmt", "sh", "-c", `test -z "$(gofmt -l . | grep -v zz_hidden_test.go)" || { gofmt -l .; exit 1; }`)
	step("vet", "go", "vet", "./...")
	step("tests", "go", "test", "-race", "-count=1", "./...")
	step("hidden", "go", "test", "-race", "-count=1", "./"+spec.Package)
	if spec.Name == "T3" {
		step("structure", "sh", filepath.Join(p.hidden, "report", "structure.sh"), copyDir)
	}
	result["diffstat"], _ = run(copyDir, "git", "diff", "--stat", "HEAD")
	result["untracked"], _ = run(copyDir, "git", "ls-files", "--others", "--exclude-standard")
	return result
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func conversation(p paths, issueID int64) []map[string]string {
	db, err := sql.Open("sqlite", "file:"+filepath.Join(p.data, "collaboration.sqlite")+"?mode=ro")
	if err != nil {
		return nil
	}
	defer db.Close()
	rows, err := db.Query(`SELECT m.type, m.verdict, m.sender, m.recipient, m.content FROM messages m
		JOIN conversations c ON c.id = m.conversation_id WHERE c.type = 'ISSUE' AND c.ref_id = ? ORDER BY m.id`, fmt.Sprint(issueID))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var kind, verdict, sender, recipient, content string
		if err := rows.Scan(&kind, &verdict, &sender, &recipient, &content); err == nil {
			out = append(out, map[string]string{"type": kind, "verdict": verdict, "from": sender, "to": recipient, "content": truncate(content, 1200)})
		}
	}
	return out
}

func TestAccept(t *testing.T) {
	p := environment(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	handle := open(t, ctx, p)
	defer handle.stop()
	for _, spec := range tasks {
		if only := os.Getenv("AE_QA_TASK"); only != "" && only != spec.Name {
			continue
		}
		view, err := handle.service.Accept(ctx, issueOf(t, p, spec.Name), "QA qualification: accepted after independent verification")
		if err != nil {
			t.Fatalf("accept %s: %v", spec.Name, err)
		}
		t.Logf("%s: %s", spec.Name, view.Phase)
	}
}
