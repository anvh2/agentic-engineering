// Package uimock is a native-agent stand-in for acceptance runs of the real
// desktop application (build tag agentmock). It is not a unit-test double: the
// Developer writes real code and runs the real test commands in its worktrees,
// the Reviewer inspects the submitted snapshot and runs the commands itself,
// and both talk to the application over the authenticated MCP endpoint. Only
// the model is absent.
package uimock

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/healthfix"
)

// Agent implements the runner's adapter contract for one harness kind.
type Agent struct {
	KindValue agent.Kind
	// Steps progress events are emitted, Pace apart, before the work starts,
	// so the Working page has a live stream to show and a load to carry.
	Steps int
	Pace  time.Duration
}

// Kind reports the harness this agent stands in for.
func (a *Agent) Kind() agent.Kind { return a.KindValue }

type client struct{ session *sdk.ClientSession }

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}

func connect(ctx context.Context, spec agent.TurnSpec) (*client, error) {
	c := sdk.NewClient(&sdk.Implementation{Name: "uimock", Version: "1"}, nil)
	session, err := c.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint: spec.MCPURL, HTTPClient: &http.Client{Transport: bearer(spec.Token)}, DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect MCP: %w", err)
	}
	return &client{session: session}, nil
}

func (c *client) call(ctx context.Context, name string, args map[string]any, out any) error {
	result, err := c.session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return fmt.Errorf("call %s: %w", name, err)
	}
	if result.IsError {
		return fmt.Errorf("%s returned a tool error", name)
	}
	if out == nil {
		return nil
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func (c *client) messages(ctx context.Context) ([]string, error) {
	var page coordination.MessagePage
	if err := c.call(ctx, "read_messages", map[string]any{"after": 0}, &page); err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	return bodies, nil
}

var okContract = regexp.MustCompile(`"status":\s*"ok"`)

// Run performs one turn.
func (a *Agent) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	session := spec.NativeSessionID
	if session == "" {
		session = spec.NewSessionID
	}
	if session == "" {
		session = agentmock.SessionID(a.KindValue, spec)
	}
	seq := 1
	emit(agentmock.SessionEvent(session))
	mcp, err := connect(ctx, spec)
	if err != nil {
		return agent.TurnResult{}, err
	}
	defer func() { _ = mcp.session.Close() }()
	var view coordination.ObjectiveView
	if err := mcp.call(ctx, "get_objective", map[string]any{}, &view); err != nil {
		return agent.TurnResult{}, err
	}
	say := func(text string) {
		seq++
		emit(a.text(seq, text))
	}
	say("Reading the objective: " + view.Title)
	if strings.Contains(view.Title, "[slow]") {
		<-ctx.Done() // stays running until stopped or the application ends
		return agent.TurnResult{NativeSessionID: session, Interrupted: true}, nil
	}
	for i := 1; i <= a.Steps; i++ {
		select {
		case <-ctx.Done():
			return agent.TurnResult{NativeSessionID: session, Interrupted: true}, nil
		case <-time.After(a.Pace):
		}
		say(fmt.Sprintf("Working, step %d of %d", i, a.Steps))
	}
	command := func(cmd string, ok bool) {
		for _, e := range agentmock.CommandEvents(a.KindValue, seq+1, cmd, ok) {
			seq++
			e.Seq = seq
			emit(e)
		}
	}
	if view.You.Duty == coordination.DutyReviewer {
		err = a.review(ctx, spec, mcp, view, say, command)
	} else {
		err = a.develop(ctx, spec, mcp, view, say, command)
	}
	if err != nil {
		return agent.TurnResult{NativeSessionID: session}, err
	}
	in, out, cache := int64(1200), int64(340), int64(0)
	cost := 0.0042
	return agent.TurnResult{
		NativeSessionID: session,
		FinalText:       "Done.",
		Usage: []agent.Usage{{
			Provider: a.KindValue, Model: "agentmock", UncachedInput: &in, CacheRead: &cache, CacheWrite: &cache,
			Output: &out, CostUSDEstimate: &cost, NormalizationVersion: agent.NormalizationVersion,
		}},
	}, nil
}

func (a *Agent) text(seq int, text string) agent.Event {
	var raw []byte
	if a.KindValue == agent.Codex {
		raw, _ = json.Marshal(map[string]any{"type": "item.completed", "item": map[string]any{"type": "agent_message", "text": text}})
		return agent.Event{Seq: seq, Type: "item.completed", Raw: raw}
	}
	raw, _ = json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
	return agent.Event{Seq: seq, Type: "assistant", Raw: raw}
}

func directories(spec agent.TurnSpec) (backend, frontend string) {
	for _, dir := range append([]string{spec.Workdir}, spec.AddDirs...) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			backend = dir
		} else if _, err := os.Stat(filepath.Join(dir, "status.mjs")); err == nil {
			frontend = dir
		}
	}
	return backend, frontend
}

func run(dir, name string, args ...string) bool {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	return cmd.Run() == nil
}

func isHealth(view coordination.ObjectiveView) bool {
	return strings.Contains(strings.ToLower(view.Title), "health")
}

func (a *Agent) develop(ctx context.Context, spec agent.TurnSpec, mcp *client, view coordination.ObjectiveView, say func(string), command func(string, bool)) error {
	task := view.Tasks[0]
	status := "ok"
	revision := task.Status == coordination.TaskSubmitted
	if strings.Contains(view.Title, "[defect]") && !revision {
		status = "OK" // a self-consistent defect that its own tests do not catch
	}
	if revision {
		bodies, err := mcp.messages(ctx)
		if err != nil {
			return err
		}
		say("Read the reviewer's findings: " + strings.Join(bodies, " | "))
	}
	if isHealth(view) {
		backend, frontend := directories(spec)
		write := func(dir, name, body string) error { return os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600) }
		for _, w := range []struct{ dir, name, body string }{
			{backend, "server.go", healthfix.BackendServer(status)}, {backend, "server_test.go", healthfix.BackendTest(status)},
			{frontend, "status.mjs", healthfix.FrontendStatus}, {frontend, "status.test.mjs", healthfix.FrontendTest},
		} {
			if w.dir == "" {
				return fmt.Errorf("the health scenario needs a Go repository and a frontend repository")
			}
			if err := write(w.dir, w.name, w.body); err != nil {
				return err
			}
		}
		say("Wrote GET /health and the frontend states; running both test suites.")
		goOK, nodeOK := run(backend, "go", "test", "./..."), run(frontend, "node", "--test")
		command(healthfix.GoTest, goOK)
		command(healthfix.NodeTest, nodeOK)
		if !goOK || !nodeOK {
			return fmt.Errorf("the Developer's own tests failed")
		}
	} else {
		note := "# " + view.Title + "\n\nChanged by the Developer.\n"
		if err := os.WriteFile(filepath.Join(spec.Workdir, "CHANGE.md"), []byte(note), 0o600); err != nil {
			return err
		}
	}
	if task.Status == coordination.TaskOpen {
		if err := mcp.call(ctx, "claim_task", map[string]any{"task_id": task.ID, "expected_revision": task.Revision}, nil); err != nil {
			return err
		}
		task.Revision++
	} else if task.Status == coordination.TaskSubmitted {
		if err := mcp.call(ctx, "update_task", map[string]any{"task_id": task.ID, "expected_revision": task.Revision, "status": coordination.TaskInProgress, "summary": "revising"}, nil); err != nil {
			return err
		}
		task.Revision++
	}
	if err := mcp.call(ctx, "update_task", map[string]any{"task_id": task.ID, "expected_revision": task.Revision, "status": coordination.TaskSubmitted, "summary": "Implemented and tested; ready for independent review."}, nil); err != nil {
		return err
	}
	for _, p := range view.Participants {
		if p.Duty == coordination.DutyReviewer {
			key := fmt.Sprintf("handoff-%s-%d", task.ID, task.Revision)
			return mcp.call(ctx, "send_message", map[string]any{"to": p.Username, "body": "Handoff: implemented and tested, please review the submitted snapshot.", "idempotency_key": key}, nil)
		}
	}
	return fmt.Errorf("no reviewer on the objective")
}

func (a *Agent) review(ctx context.Context, spec agent.TurnSpec, mcp *client, view coordination.ObjectiveView, say func(string), command func(string, bool)) error {
	if strings.Contains(view.Title, "[fail]") {
		return nil // ends the turn without a verdict, which fails the execution
	}
	criteria := 0
	for _, line := range strings.Split(view.AcceptanceCriteria, "\n") {
		if strings.TrimSpace(line) != "" {
			criteria++
		}
	}
	criteria = max(criteria, 1)
	type result struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Evidence string `json:"evidence"`
		Command  string `json:"command,omitempty"`
	}
	results := make([]result, criteria)
	for i := range results {
		results[i] = result{ID: fmt.Sprintf("AC-%d", i+1), Status: "PASSED", Evidence: "Inspected the submitted snapshot."}
	}
	verdict, summary := coordination.VerdictApproved, "All criteria hold on the submitted snapshot."
	if isHealth(view) {
		backend, frontend := directories(spec)
		goOK, nodeOK := run(backend, "go", "test", "./..."), run(frontend, "node", "--test")
		command(healthfix.GoTest, goOK)
		command(healthfix.NodeTest, nodeOK)
		source, err := os.ReadFile(filepath.Join(backend, "server.go"))
		if err != nil {
			return err
		}
		say("Ran both suites in the review worktrees and read server.go.")
		if criteria >= 5 {
			results[3].Command, results[4].Command = healthfix.GoTest, healthfix.NodeTest
		}
		if !okContract.Match(source) || !goOK || !nodeOK {
			verdict, summary = coordination.VerdictChangesRequested, `Change the status value to lower case: the contract is {"status":"ok"}.`
			results[0].Status, results[0].Evidence = "FAILED", `server.go does not return {"status":"ok"}.`
		}
	}
	raw, err := json.Marshal(results)
	if err != nil {
		return err
	}
	return mcp.call(ctx, "submit_review", map[string]any{"verdict": verdict, "summary": summary, "verification": string(raw)}, nil)
}
