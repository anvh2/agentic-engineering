package execfixture

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
)

// Collaborator is the collaboration surface one mock turn uses, with the same
// operations a native agent reaches through MCP.
type Collaborator interface {
	Objective(context.Context) (core.ObjectiveView, error)
	Claim(ctx context.Context, taskID string, revision int64) error
	Update(ctx context.Context, taskID string, revision int64, status core.TaskStatus, summary string) error
	Send(ctx context.Context, to, body, key string) error
	Review(ctx context.Context, verdict core.Verdict, summary, verification string) error
	// Messages reads the bodies of every message addressed to the agent.
	Messages(ctx context.Context) ([]string, error)
	// Unread reads only the messages not fetched before, as an agent that
	// omits the after argument does.
	Unread(ctx context.Context) ([]string, error)
	Close() error
}

// Collaborate authenticates the turn on the configured transport.
func (f *Fixture) Collaborate(ctx context.Context, spec agent.TurnSpec) (Collaborator, error) {
	if !f.options.MCP {
		principal, err := f.Core.Authenticate(ctx, spec.Token)
		if err != nil {
			return nil, err
		}
		return &direct{service: f.Core, principal: principal}, nil
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "agentmock", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             spec.MCPURL,
		HTTPClient:           &http.Client{Transport: bearer(spec.Token)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect MCP: %w", err)
	}
	return &remote{session: session}, nil
}

type bearer string

func (b bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}

type direct struct {
	service   *core.Service
	principal core.Principal
}

func (d *direct) Objective(ctx context.Context) (core.ObjectiveView, error) {
	return d.service.GetObjective(ctx, d.principal)
}

func (d *direct) Claim(ctx context.Context, taskID string, revision int64) error {
	_, err := d.service.ClaimTask(ctx, d.principal, taskID, revision)
	return err
}

func (d *direct) Update(ctx context.Context, taskID string, revision int64, status core.TaskStatus, summary string) error {
	input := core.UpdateTaskInput{
		TaskID:           taskID,
		ExpectedRevision: revision,
		Status:           status,
		Summary:          summary,
	}
	_, err := d.service.UpdateTask(ctx, d.principal, input)
	return err
}

func (d *direct) Send(ctx context.Context, to, body, key string) error {
	_, err := d.service.SendMessage(ctx, d.principal, core.SendMessageInput{To: to, Body: body, IdempotencyKey: key})
	return err
}

func (d *direct) Review(ctx context.Context, verdict core.Verdict, summary, verification string) error {
	_, err := d.service.SubmitReview(ctx, d.principal, core.SubmitReviewInput{Verdict: verdict, Summary: summary, Verification: verification})
	return err
}

func (d *direct) Messages(ctx context.Context) ([]string, error) {
	page, err := d.service.ReadMessages(ctx, d.principal, 0, 0)
	if err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	return bodies, nil
}

func (d *direct) Unread(ctx context.Context) ([]string, error) {
	page, err := d.service.ReadMessages(ctx, d.principal, core.AfterUnread, 0)
	if err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	return bodies, nil
}

func (d *direct) Close() error { return nil }

type remote struct{ session *sdk.ClientSession }

func (r *remote) call(ctx context.Context, name string, arguments map[string]any, out any) error {
	result, err := r.session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments})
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

func (r *remote) Objective(ctx context.Context) (core.ObjectiveView, error) {
	var view core.ObjectiveView
	err := r.call(ctx, "get_objective", map[string]any{}, &view)
	return view, err
}

func (r *remote) Claim(ctx context.Context, taskID string, revision int64) error {
	return r.call(ctx, "claim_task", map[string]any{"task_id": taskID, "expected_revision": revision}, nil)
}

func (r *remote) Update(ctx context.Context, taskID string, revision int64, status core.TaskStatus, summary string) error {
	arguments := map[string]any{
		"task_id":           taskID,
		"expected_revision": revision,
		"status":            status,
		"summary":           summary,
	}
	return r.call(ctx, "update_task", arguments, nil)
}

func (r *remote) Send(ctx context.Context, to, body, key string) error {
	return r.call(ctx, "send_message", map[string]any{"to": to, "body": body, "idempotency_key": key}, nil)
}

func (r *remote) Review(ctx context.Context, verdict core.Verdict, summary, verification string) error {
	return r.call(ctx, "submit_review", map[string]any{"verdict": verdict, "summary": summary, "verification": verification}, nil)
}

func (r *remote) Messages(ctx context.Context) ([]string, error) {
	var page core.MessagePage
	if err := r.call(ctx, "read_messages", map[string]any{"after": 0}, &page); err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	return bodies, nil
}

func (r *remote) Unread(ctx context.Context) ([]string, error) {
	var page core.MessagePage
	if err := r.call(ctx, "read_messages", map[string]any{}, &page); err != nil {
		return nil, err
	}
	bodies := make([]string, 0, len(page.Messages))
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	return bodies, nil
}

func (r *remote) Close() error { return r.session.Close() }

// WithCollaborator runs work as the turn's agent, over the same transport the
// native CLI would use.
func (f *Fixture) WithCollaborator(ctx context.Context, spec agent.TurnSpec, work func(Collaborator) error) error {
	return f.with(ctx, spec, work)
}

func (f *Fixture) with(ctx context.Context, spec agent.TurnSpec, work func(Collaborator) error) (err error) {
	collaborator, err := f.Collaborate(ctx, spec)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, collaborator.Close()) }()
	return work(collaborator)
}

func key(spec agent.TurnSpec, purpose string) string {
	sum := sha256.Sum256([]byte(spec.Token + purpose))
	return hex.EncodeToString(sum[:16])
}

// WriteFiles writes "<repository index>/<name>" entries into the turn's
// worktrees: the working directory first, then the additional directories.
func WriteFiles(spec agent.TurnSpec, files map[string]string) error {
	directories := append([]string{spec.Workdir}, spec.AddDirs...)
	for path, content := range files {
		index, name, ok := strings.Cut(path, "/")
		if !ok {
			return fmt.Errorf("invalid fixture path %q", path)
		}
		i, err := strconv.Atoi(index)
		if err != nil || i >= len(directories) {
			return fmt.Errorf("invalid repository index in %q", path)
		}
		if err := os.WriteFile(filepath.Join(directories[i], name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Submit moves the task to submitted and hands it off to the reviewer.
func (f *Fixture) Submit(ctx context.Context, spec agent.TurnSpec, summary string) error {
	return f.with(ctx, spec, func(c Collaborator) error {
		view, err := c.Objective(ctx)
		if err != nil {
			return err
		}
		task := view.Tasks[0]
		switch task.Status {
		case core.TaskOpen:
			if err := c.Claim(ctx, task.ID, task.Revision); err != nil {
				return err
			}
			task.Revision++
		case core.TaskSubmitted:
			if err := c.Update(ctx, task.ID, task.Revision, core.TaskInProgress, "revising"); err != nil {
				return err
			}
			task.Revision++
		}
		if err := c.Update(ctx, task.ID, task.Revision, core.TaskSubmitted, summary); err != nil {
			return err
		}
		return c.Send(ctx, f.Reviewer.Username, "Handoff: "+summary, key(spec, "handoff"))
	})
}

// Implement is an assignee turn that edits files, submits and hands off.
func (f *Fixture) Implement(files map[string]string, usage ...agent.Usage) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: "Implemented and handed off.", Usage: usage},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			if err := WriteFiles(spec, files); err != nil {
				return err
			}
			return f.Submit(ctx, spec, "Updated the files and checked them.")
		},
	}
}

// Review is a reviewer turn that records a verdict. Events are the commands the
// harness reported before the verdict.
func (f *Fixture) Review(verdict core.Verdict, verification string, events []agent.Event, usage ...agent.Usage) agentmock.Response {
	return agentmock.Response{
		Events: events,
		Result: agent.TurnResult{FinalText: "Reviewed.", Usage: usage},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			return f.with(ctx, spec, func(c Collaborator) error {
				return c.Review(ctx, verdict, "Findings for "+string(verdict), verification)
			})
		},
	}
}

// Reply is a turn that only answers the Director.
func (f *Fixture) Reply(body string) agentmock.Response {
	return agentmock.Response{
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			return f.with(ctx, spec, func(c Collaborator) error {
				return c.Send(ctx, core.UsernameHuman, body, key(spec, "reply"))
			})
		},
	}
}

// Idle is a turn that ends successfully without doing anything.
func (f *Fixture) Idle() agentmock.Response {
	return agentmock.Response{Do: func(context.Context, agent.TurnSpec) error { return nil }}
}

// Hang writes files and then runs until the turn is cancelled. Started closes
// once the partial work is on disk.
func (f *Fixture) Hang(files map[string]string, started chan<- agent.TurnSpec) agentmock.Response {
	return agentmock.Response{
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			if err := WriteFiles(spec, files); err != nil {
				return err
			}
			started <- spec
			<-ctx.Done()
			return nil
		},
	}
}

// Passed builds a verification report that passes the numbered criteria. A
// command cites the check the reviewer ran for that criterion.
func Passed(commands ...string) string {
	type result struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Evidence string `json:"evidence"`
		Command  string `json:"command,omitempty"`
	}
	out := make([]result, len(commands))
	for i, command := range commands {
		out[i] = result{
			ID:       "AC-" + strconv.Itoa(i+1),
			Status:   "PASSED",
			Evidence: "Inspected the submitted snapshot.",
			Command:  command,
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	return string(raw)
}
