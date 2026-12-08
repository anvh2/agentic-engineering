package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

type fakeCore struct {
	mu      sync.Mutex
	revoked bool
	err     error
	last    core.Principal
	calls   int
}

func (f *fakeCore) Authenticate(_ context.Context, token string) (core.Principal, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.revoked || (token != "alpha" && token != "beta") {
		return core.Principal{}, errors.New("secret token database path")
	}
	return core.Principal{
		SessionID:     token,
		TurnID:        token + "-turn",
		ParticipantID: token,
		ProjectID:     token + "-project",
		ObjectiveID:   token + "-objective",
		Username:      token,
	}, nil
}
func (f *fakeCore) record(p core.Principal) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last = p
	f.calls++
	if f.revoked {
		return erp.Unauthenticated
	}
	return f.err
}
func (f *fakeCore) SendMessage(_ context.Context, p core.Principal, in core.SendMessageInput) (core.Message, error) {
	return core.Message{Seq: 7, ID: p.ObjectiveID + "-message", From: p.Username, To: in.To, Body: in.Body, ObjectiveID: p.ObjectiveID}, f.record(p)
}
func (f *fakeCore) ReadMessages(_ context.Context, p core.Principal, after int64, limit int) (core.MessagePage, error) {
	messages := []core.Message{{Seq: after + 1, ID: "m1", ObjectiveID: p.ObjectiveID, From: "bob", Body: "hello"}}
	return core.MessagePage{Messages: messages, NextAfter: after + 1}, f.record(p)
}
func (f *fakeCore) GetObjective(_ context.Context, p core.Principal) (core.ObjectiveView, error) {
	return core.ObjectiveView{ID: p.ObjectiveID}, f.record(p)
}
func (f *fakeCore) ClaimTask(_ context.Context, p core.Principal, id string, rev int64) (core.Task, error) {
	return core.Task{ID: id, Owner: p.Username, Revision: rev + 1}, f.record(p)
}
func (f *fakeCore) UpdateTask(_ context.Context, p core.Principal, in core.UpdateTaskInput) (core.Task, error) {
	return core.Task{ID: in.TaskID, Title: "task title", Description: "task description", Status: in.Status, Owner: p.Username,
		Summary: in.Summary, Revision: in.ExpectedRevision + 1}, f.record(p)
}
func (f *fakeCore) SubmitReview(_ context.Context, p core.Principal, in core.SubmitReviewInput) (core.Review, error) {
	return core.Review{ID: p.ObjectiveID + "-review", ObjectiveID: p.ObjectiveID, Verdict: in.Verdict, Summary: in.Summary,
		Verification: in.Verification}, f.record(p)
}
func handler(t *testing.T, f *fakeCore) http.Handler {
	t.Helper()
	h, err := NewHandler(f, "127.0.0.1:43999", logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	return h
}
func rpc(t *testing.T, h http.Handler, token, method string, params any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:43999/mcp", strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2025-06-18")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func call(t *testing.T, h http.Handler, token, name string, args any) *httptest.ResponseRecorder {
	return rpc(t, h, token, "tools/call", map[string]any{"name": name, "arguments": args})
}
func TestProtocolAndPrincipal(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	init := rpc(t, h, "alpha", "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"}})
	if init.Code != 200 || !strings.Contains(init.Body.String(), "agentic-engineering") {
		t.Fatalf("init %d %s", init.Code, init.Body)
	}
	list := rpc(t, h, "alpha", "tools/list", map[string]any{})
	var listed struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil || len(listed.Result.Tools) != len(agent.CollaborationTools) {
		t.Fatalf("tools %s %v", list.Body, err)
	}
	for _, token := range []string{"alpha", "beta"} {
		w := call(t, h, token, "send_message", map[string]any{"body": "hello", "idempotency_key": "k"})
		if w.Code != 200 || !strings.Contains(w.Body.String(), token+"-objective-message") {
			t.Fatalf("call %d %s", w.Code, w.Body)
		}
		if f.last.SessionID != token {
			t.Fatal("principal crossed requests")
		}
	}
}
func TestRejectsForgedIdentityAndInvalidArguments(t *testing.T) {
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{"get_objective", map[string]any{"project_id": "foreign"}},
		{
			"send_message",
			map[string]any{"body": "x", "idempotency_key": "k", "author": "human"},
		},
		{
			"send_message",
			map[string]any{"body": strings.Repeat("x", core.MaxMessageBytes+1), "idempotency_key": "k"},
		},
		{"read_messages", map[string]any{"after": -1}},
		{"read_messages", map[string]any{"after": 0, "limit": 201}},
		{"claim_task", map[string]any{"task_id": "x", "expected_revision": -1}},
		{
			"update_task",
			map[string]any{"task_id": "x", "expected_revision": 1, "status": "accepted", "summary": "trust me"},
		},
		{
			"submit_review",
			map[string]any{"verdict": "accepted", "summary": "x", "verification": "y"},
		},
		{"submit_review", map[string]any{"verdict": "APPROVED", "summary": "x"}},
	} {
		t.Run(tc.name+fmt.Sprint(len(tc.args)), func(t *testing.T) {
			f := &fakeCore{}
			w := call(t, handler(t, f), "alpha", tc.name, tc.args)
			if f.calls != 0 {
				t.Fatalf("invalid arguments reached core: %s", w.Body)
			}
			if !strings.Contains(w.Body.String(), "error") && !strings.Contains(w.Body.String(), "isError") {
				t.Fatalf("not rejected %s", w.Body)
			}
		})
	}
}
func TestHTTPBoundary(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	for _, tc := range []struct {
		name, host, origin, token, path string
		size                            int
		want                            int
	}{
		{name: "no token", host: "127.0.0.1:43999", path: "/mcp", want: 401},
		{
			name:  "bad token",
			host:  "127.0.0.1:43999",
			token: "invalid",
			path:  "/mcp",
			want:  401,
		},
		{
			name:  "foreign host",
			host:  "attacker.test:43999",
			token: "alpha",
			path:  "/mcp",
			want:  403,
		},
		{
			name:   "foreign origin",
			host:   "127.0.0.1:43999",
			origin: "https://attacker.test",
			token:  "alpha",
			path:   "/mcp",
			want:   403,
		},
		{
			name:   "null origin",
			host:   "127.0.0.1:43999",
			origin: "null",
			token:  "alpha",
			path:   "/mcp",
			want:   403,
		},
		{
			name:  "query",
			host:  "127.0.0.1:43999",
			token: "alpha",
			path:  "/mcp?token=x",
			want:  404,
		},
		{
			name:  "oversize",
			host:  "127.0.0.1:43999",
			token: "alpha",
			path:  "/mcp",
			size:  MaxRequestBytes + 1,
			want:  413,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://"+tc.host+tc.path, strings.NewReader(strings.Repeat("x", tc.size)))
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d %s", w.Code, tc.want, w.Body)
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatal("internal error leaked")
			}
		})
	}
	if f.calls != 0 {
		t.Fatal("unauthorized request reached core")
	}
}
func TestErrorsRedactedAndRevocationRechecked(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	for _, err := range []error{errors.New("secret /private/database.db"), fmt.Errorf("%w: secret", erp.Conflict)} {
		f.err = err
		w := call(t, h, "alpha", "get_objective", map[string]any{})
		if strings.Contains(w.Body.String(), "secret") || !strings.Contains(w.Body.String(), "isError") {
			t.Fatalf("unsafe error %s", w.Body)
		}
	}
	f.revoked = true
	w := call(t, h, "alpha", "get_objective", map[string]any{})
	if w.Code != 401 {
		t.Fatalf("revoked %d", w.Code)
	}
}

type localTransport struct {
	h     http.Handler
	token string
}

func (tr localTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tr.token)
	w := httptest.NewRecorder()
	tr.h.ServeHTTP(w, r)
	return w.Result(), nil
}
func TestOfficialSDKClient(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := sdk.NewClient(&sdk.Implementation{Name: "native-protocol-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:   "http://127.0.0.1:43999/mcp",
		HTTPClient: &http.Client{Transport: localTransport{h, "alpha"}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Error(err)
		}
	}()
	listed, err := session.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != len(agent.CollaborationTools) {
		t.Fatalf("list %v %v", listed, err)
	}
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "get_objective", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("call %v %v", result, err)
	}
}
func TestConcurrentPrincipals(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			token := "alpha"
			if i%2 == 0 {
				token = "beta"
			}
			w := call(t, h, token, "get_objective", map[string]any{})
			if !strings.Contains(w.Body.String(), token+"-objective") {
				t.Errorf("scope mixed: %s", w.Body)
			}
		}(i)
	}
	wg.Wait()
}

// AEP-08 Attempt 2: a reviewer's verification over the limit was refused with a
// bare "invalid argument", and it had to guess why. The refusal now names the
// field and both sizes, and never echoes the submitted content.
func TestOversizedReviewNamesTheLimitWithoutEchoingContent(t *testing.T) {
	for _, field := range []string{"summary", "verification"} {
		t.Run(field, func(t *testing.T) {
			args := map[string]any{"verdict": "APPROVED", "summary": "ok", "verification": "[]"}
			args[field] = strings.Repeat("Z", core.MaxSummaryBytes+1)
			f := &fakeCore{}
			body := call(t, handler(t, f), "alpha", "submit_review", args).Body.String()
			if f.calls != 0 || !strings.Contains(body, "isError") {
				t.Fatalf("an oversized review must be refused before core: %s", body)
			}
			want := fmt.Sprintf("%s is %d bytes; the limit is %d bytes", field, core.MaxSummaryBytes+1, core.MaxSummaryBytes)
			if !strings.Contains(body, want) || strings.Contains(body, "ZZZZ") {
				t.Fatalf("the refusal must name the limit and never echo content: %s", body)
			}
		})
	}
}

func TestReadMessagesKeepsCursorAndIdentifiersWithoutRepeatingTheObjective(t *testing.T) {
	w := call(t, handler(t, &fakeCore{}), "alpha", "read_messages", map[string]any{"after": 4})
	body := w.Body.String()
	if strings.Contains(body, "objective_id") || strings.Contains(body, "alpha-objective") {
		t.Fatalf("objective repeated per message: %s", body)
	}
	for _, want := range []string{`"seq":5`, `"id":"m1"`, `"from":"bob"`, `"body":"hello"`, `"next_after":5`, `"has_more":false`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
}

// TestMutationsReturnReceiptsWithoutEchoingContent pins the M1 bound on
// mutation results: identifiers, state and revision come back; the content the
// agent just sent does not.
func TestMutationsReturnReceiptsWithoutEchoingContent(t *testing.T) {
	h := handler(t, &fakeCore{})
	const secret = "CONTENT-THE-AGENT-ALREADY-HOLDS"
	for _, tc := range []struct {
		name string
		args map[string]any
		want map[string]any
	}{
		{"send_message", map[string]any{"to": "bob", "body": secret, "idempotency_key": "k"},
			map[string]any{"seq": 7.0, "id": "alpha-objective-message", "to": "bob"}},
		{"claim_task", map[string]any{"task_id": "t1", "expected_revision": 2},
			map[string]any{"id": "t1", "owner": "alpha", "revision": 3.0}},
		{"update_task", map[string]any{"task_id": "t1", "expected_revision": 3, "status": "SUBMITTED", "summary": secret},
			map[string]any{"id": "t1", "status": "SUBMITTED", "owner": "alpha", "revision": 4.0}},
		{"submit_review", map[string]any{"verdict": "APPROVED", "summary": secret, "verification": secret},
			map[string]any{"id": "alpha-objective-review", "verdict": "APPROVED"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := call(t, h, "alpha", tc.name, tc.args)
			var out struct {
				Result struct {
					IsError    bool           `json:"isError"`
					Structured map[string]any `json:"structuredContent"`
				} `json:"result"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Result.IsError {
				t.Fatalf("call %d %s %v", w.Code, w.Body, err)
			}
			for _, leaked := range []string{secret, "task title", "task description", "objective_id"} {
				if strings.Contains(w.Body.String(), leaked) {
					t.Fatalf("result echoes %q: %s", leaked, w.Body)
				}
			}
			for key, value := range tc.want {
				if out.Result.Structured[key] != value {
					t.Fatalf("%s = %v, want %v in %s", key, out.Result.Structured[key], value, w.Body)
				}
			}
		})
	}
}
