package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// backend is an in-memory stand-in for the records, work and workflow
// services. It records the actor each write was attributed to.
type backend struct {
	mu       sync.Mutex
	projects []projectapi.Project
	issues   []workapi.Issue
	agents   []teamapi.Agent
	notified []int64
	actors   []models.Actor
	closed   []string
	delay    atomic.Int64
}

func newBackend() *backend {
	b := &backend{
		projects: []projectapi.Project{
			{Project: models.Project{ID: 1, Name: "Antra", Key: "AEP"}},
			{Project: models.Project{ID: 2, Name: "Other", Key: "OTH"}},
		},
		agents: []teamapi.Agent{
			{Agent: models.Agent{ID: 7, Username: "dev", Name: "Dev Agent", Status: models.AgentStatusActive}},
			{Agent: models.Agent{ID: 8, Username: "rev", Name: "Rev Agent", Status: models.AgentStatusActive}},
			{Agent: models.Agent{ID: 9, Username: "twin", Name: "Dev Agent", Status: models.AgentStatusActive}},
			{Agent: models.Agent{ID: 10, Username: "old", Name: "Old Agent", Status: models.AgentStatusInactive}},
		},
	}
	b.seed(1, "Seeded issue", models.IssueStatusTodo)
	b.seed(2, "Other project issue", models.IssueStatusBacklog)
	return b
}

func (b *backend) seed(project int64, title string, status models.IssueStatus) workapi.Issue {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.insert(models.Issue{ProjectID: project, Title: title, Status: status, Priority: models.IssuePriorityMedium})
}

func (b *backend) insert(issue models.Issue) workapi.Issue {
	issue.ID = int64(len(b.issues) + 1)
	prefix := "AEP"
	if issue.ProjectID == 2 {
		prefix = "OTH"
	}
	issue.Key = fmt.Sprintf("%s-%d", prefix, issue.ID)
	issue.Version = 1
	saved := workapi.Issue{Issue: issue, Comments: []models.IssueComment{}, Activities: []models.IssueActivity{}}
	b.issues = append(b.issues, saved)
	return saved
}

func (b *backend) Projects(context.Context) ([]projectapi.Project, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]projectapi.Project(nil), b.projects...), nil
}

func (b *backend) Issues(context.Context) ([]workapi.Issue, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]workapi.Issue(nil), b.issues...), nil
}

func (b *backend) Roles(context.Context) ([]models.Role, error) {
	return []models.Role{
		{ID: 2, Name: "Reviewer", Status: models.RoleStatusActive, Instructions: "Review changes."},
		{ID: 1, Name: "Developer", Status: models.RoleStatusActive, Instructions: "Write code."},
		{ID: 3, Name: "Retired", Status: models.RoleStatusInactive},
	}, nil
}

func (b *backend) Agents(_ context.Context, status models.AgentStatus) ([]teamapi.Agent, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []teamapi.Agent
	for _, agent := range b.agents {
		if agent.Status == status {
			out = append(out, agent)
		}
	}
	return out, nil
}

func (b *backend) Save(ctx context.Context, issue models.Issue) (workapi.Issue, error) {
	if delay := time.Duration(b.delay.Load()); delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return workapi.Issue{}, ctx.Err()
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.actors = append(b.actors, models.ActorFrom(ctx))
	if strings.TrimSpace(issue.Title) == "" {
		return workapi.Issue{}, erp.Invalid(erp.IssueTitleRequired)
	}
	if issue.ID == 0 {
		found := false
		for _, p := range b.projects {
			found = found || p.ID == issue.ProjectID
		}
		if !found {
			return workapi.Issue{}, erp.NotFound
		}
		return b.insert(issue), nil
	}
	for i, current := range b.issues {
		if current.ID != issue.ID {
			continue
		}
		if current.Version != issue.Version {
			return workapi.Issue{}, erp.Conflict
		}
		issue.Version++
		b.issues[i].Issue = issue
		return b.issues[i], nil
	}
	return workapi.Issue{}, erp.NotFound
}

func (b *backend) CompleteManually(ctx context.Context, id, version int64, reason string) (workapi.Issue, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	issue := &b.issues[id-1]
	if issue.Version != version {
		return workapi.Issue{}, erp.Conflict
	}
	issue.Status, issue.Version = models.IssueStatusDone, version+1
	b.closed = append(b.closed, issue.Key+" "+string(models.ActorFrom(ctx))+" "+reason)
	return *issue, nil
}

func (b *backend) Comment(ctx context.Context, issueID int64, key, body string) (executionapi.CommentResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.actors = append(b.actors, models.ActorFrom(ctx))
	for i := range b.issues {
		if b.issues[i].ID != issueID {
			continue
		}
		for _, existing := range b.issues[i].Comments {
			if *existing.Key == key {
				return executionapi.CommentResult{Disposition: "recorded", Recipients: []string{}}, nil
			}
		}
		k := key
		b.issues[i].Comments = append(b.issues[i].Comments, models.IssueComment{
			ID:      int64(len(b.issues[i].Comments) + 1),
			IssueID: issueID,
			Key:     &k,
			Actor:   models.ActorFrom(ctx),
			Content: body,
		})
		return executionapi.CommentResult{Disposition: "recorded", Recipients: []string{}}, nil
	}
	return executionapi.CommentResult{}, erp.IssueNotFound
}

func (b *backend) notify(id int64) {
	b.mu.Lock()
	b.notified = append(b.notified, id)
	b.mu.Unlock()
}

func (b *backend) snapshot() (notified []int64, actors []models.Actor) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]int64(nil), b.notified...), append([]models.Actor(nil), b.actors...)
}

// harness runs a real Server on a temporary unix socket.
type harness struct {
	backend *backend
	runs    *runs
	pages   *pages
	docs    *docs
	recall  *recall
	goals   *goals
	ci      CI
	confirm Confirm
	grants  *Grants
	server  *Server
	socket  string
	ready   atomic.Bool
}

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "acli")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	goals := &goals{}
	h := &harness{
		backend: newBackend(),
		runs:    newRuns(),
		pages:   &pages{},
		docs:    newDocs(goals),
		recall:  &recall{},
		goals:   goals,
		socket:  filepath.Join(shortDir(t), "data", SocketName),
	}
	h.ready.Store(true)
	h.grants = NewGrants(h.socket)
	server, err := Listen(h.socket, h.grants, h.sources(), logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	h.server = server
	t.Cleanup(func() {
		if err := server.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return h
}

func (h *harness) sources() Sources {
	ready := func() error {
		if h.ready.Load() {
			return nil
		}
		return erp.NotReady
	}
	return Sources{
		Records:  func() (Records, error) { return h.backend, ready() },
		Work:     func() (Work, error) { return h.backend, ready() },
		Comments: func() (Comments, error) { return h.backend, ready() },
		Executions: func() (Executions, error) {
			return h.runs, ready()
		},
		Conversations: func() (Conversations, error) {
			return h.pages, ready()
		},
		Documents: func() (Documents, error) {
			return h.docs, ready()
		},
		Memory: func() (Memory, error) {
			return h.recall, ready()
		},
		Objectives: func() (Objectives, error) {
			return h.goals, ready()
		},
		CI: func() (CI, error) {
			if h.ci == nil {
				return nil, erp.NotReady
			}
			return h.ci, ready()
		},
		Confirm: func(ctx context.Context, scope Scope, title, message string) (collaborationapi.Confirmation, error) {
			if h.confirm == nil {
				return collaborationapi.Confirmation{}, errors.New("no turn is running in this conversation")
			}
			return h.confirm(ctx, scope, title, message)
		},
		Notify: h.backend.notify,
	}
}

func (h *harness) client(t *testing.T, scope Scope) *Client {
	t.Helper()
	creds, revoke := h.grants.Issue(scope, time.Hour)
	t.Cleanup(revoke)
	return NewClient(creds.Socket, creds.Token)
}

// run executes the antra command line with a fresh grant for scope.
func (h *harness) run(t *testing.T, scope Scope, args ...string) (int, string, string) {
	t.Helper()
	creds, revoke := h.grants.Issue(scope, time.Hour)
	t.Cleanup(revoke)
	return runWith(creds.Env(), args...)
}

func runWith(env map[string]string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Main(context.Background(), args, IO{Stdout: &stdout, Stderr: &stderr, Getenv: func(k string) string { return env[k] }})
	return code, stdout.String(), stderr.String()
}

var (
	projectAgent = Scope{AgentID: 7, AgentName: "dev", ProjectID: 1, Label: "test"}
	directorChat = Scope{AgentID: 8, AgentName: "rev", Label: "director console"}
)

func code(err error) string {
	var public *Error
	if errors.As(err, &public) {
		return public.Code
	}
	return ""
}

func TestListenMakesAPrivateSocketAndRemovesItOnClose(t *testing.T) {
	h := newHarness(t)
	info, err := os.Lstat(h.socket)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Type() != os.ModeSocket || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %v", info.Mode())
	}
	if dir, err := os.Stat(filepath.Dir(h.socket)); err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("socket directory = %v, %v", dir.Mode(), err)
	}
	if err := h.server.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(h.socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket after close = %v", err)
	}
	if err := h.server.Close(context.Background()); err != nil {
		t.Fatalf("second close = %v", err)
	}
}

func TestListenReplacesAStaleSocketButNotALiveOneOrAFile(t *testing.T) {
	dir := shortDir(t)
	stale := filepath.Join(dir, "stale.sock")
	listener, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	listener.(*net.UnixListener).SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	b := newBackend()
	sources := Sources{
		Records:  func() (Records, error) { return b, nil },
		Work:     func() (Work, error) { return b, nil },
		Comments: func() (Comments, error) { return b, nil },
	}
	server, err := Listen(stale, NewGrants(stale), sources, logr.Discard())
	if err != nil {
		t.Fatalf("a stale socket = %v", err)
	}
	if _, err := Listen(stale, NewGrants(stale), sources, logr.Discard()); err == nil {
		t.Fatal("a second server replaced a live socket")
	}
	if err := server.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file.sock")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(file, NewGrants(file), sources, logr.Discard()); err == nil {
		t.Fatal("a regular file was replaced")
	}
	if _, err := Listen(filepath.Join(dir, strings.Repeat("x", 120)), NewGrants(""), sources, logr.Discard()); err == nil {
		t.Fatal("an over-long socket path was accepted")
	}
	if _, err := Listen(file, nil, sources, logr.Discard()); err == nil {
		t.Fatal("a server without grants was started")
	}
}

func TestRequestsNeedALiveGrant(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := NewClient(h.socket, "not-a-token").ListIssues(ctx, ListRequest{}); code(err) != CodeUnauthorized {
		t.Fatalf("unknown token = %v", err)
	}
	creds, revoke := h.grants.Issue(projectAgent, time.Hour)
	client := NewClient(creds.Socket, creds.Token)
	if _, err := client.ListIssues(ctx, ListRequest{}); err != nil {
		t.Fatalf("live token = %v", err)
	}
	revoke()
	if _, err := client.ListIssues(ctx, ListRequest{}); code(err) != CodeUnauthorized {
		t.Fatalf("revoked token = %v", err)
	}
	expired, _ := h.grants.Issue(projectAgent, time.Nanosecond)
	time.Sleep(time.Millisecond)
	if _, err := NewClient(expired.Socket, expired.Token).ListIssues(ctx, ListRequest{}); code(err) != CodeUnauthorized {
		t.Fatalf("expired token = %v", err)
	}
	for name, header := range map[string][]string{"missing": nil, "basic": {"Basic abc"}, "twice": {"Bearer a", "Bearer b"}} {
		req, _ := http.NewRequest(http.MethodGet, "http://antra/v1/issues", nil)
		for _, value := range header {
			req.Header.Add("Authorization", value)
		}
		resp, err := NewClient(h.socket, "").http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s authorization = %d", name, resp.StatusCode)
		}
	}
	if code, _, _ := runWith(map[string]string{envSocket: h.socket, envToken: "bogus"}, "issue", "list"); code != ExitUnauthorized {
		t.Fatalf("unknown token exit = %d", code)
	}
}

func TestRequestsBeforeTheRuntimeIsReadyAnswerNotReady(t *testing.T) {
	h := newHarness(t)
	h.ready.Store(false)
	if _, err := h.client(t, projectAgent).ListIssues(context.Background(), ListRequest{}); code(err) != CodeNotReady {
		t.Fatalf("list before ready = %v", err)
	}
	exit, stdout, _ := h.run(t, projectAgent, "issue", "create", "--title", "x", "--json")
	if exit != ExitUnavailable || !strings.Contains(stdout, `"not_ready"`) {
		t.Fatalf("create before ready = %d %s", exit, stdout)
	}
}

func TestUnknownOperationsAndOversizedBodiesAreRefused(t *testing.T) {
	h := newHarness(t)
	client := h.client(t, projectAgent)
	var out map[string]any
	if err := client.do(context.Background(), http.MethodGet, "/v1/nothing", nil, nil, &out); code(err) != CodeNotFound {
		t.Fatalf("unknown route = %v", err)
	}
	huge := CreateRequest{Title: "big", Description: strings.Repeat("x", MaxRequestBytes)}
	if _, err := client.CreateIssue(context.Background(), huge); code(err) != CodeInvalid {
		t.Fatalf("oversized body = %v", err)
	}
	if err := client.do(context.Background(), http.MethodPost, "/v1/issues", nil, map[string]string{"title": "x", "owner": "me"}, &out); code(err) != CodeInvalid {
		t.Fatalf("unknown field = %v", err)
	}
}

func TestParallelCreatesMakeDistinctIssues(t *testing.T) {
	h := newHarness(t)
	client := h.client(t, projectAgent)
	const n = 20
	keys := make(chan string, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := client.CreateIssue(context.Background(), CreateRequest{Title: fmt.Sprintf("parallel %d", i)})
			if err != nil {
				t.Error(err)
				return
			}
			keys <- result.Issue.Key
		}()
	}
	wg.Wait()
	close(keys)
	seen := map[string]bool{}
	for key := range keys {
		if seen[key] {
			t.Fatalf("duplicate key %s", key)
		}
		seen[key] = true
	}
	notified, actors := h.backend.snapshot()
	if len(seen) != n || len(notified) != n || len(actors) != n {
		t.Fatalf("created %d, notified %d, writes %d", len(seen), len(notified), len(actors))
	}
}

func TestAServerTimeoutAndAClientCancellationEndTheRequest(t *testing.T) {
	h := newHarness(t)
	h.backend.delay.Store(int64(time.Second))
	h.server.timeout.Store(int64(50 * time.Millisecond))
	client := h.client(t, projectAgent)
	if _, err := client.CreateIssue(context.Background(), CreateRequest{Title: "slow"}); code(err) != CodeTimeout {
		t.Fatalf("server timeout = %v", err)
	}
	h.server.timeout.Store(int64(time.Minute))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(50 * time.Millisecond); cancel() }()
	if _, err := client.CreateIssue(ctx, CreateRequest{Title: "canceled"}); code(err) != CodeCanceled {
		t.Fatalf("client cancellation = %v", err)
	}
	exit, stdout, _ := h.run(t, projectAgent, "issue", "create", "--title", "slow", "--timeout", "50ms", "--json")
	if exit != ExitFailure || !strings.Contains(stdout, `"timeout"`) {
		t.Fatalf("--timeout = %d %s", exit, stdout)
	}
}

// leadMessage is one call that reached the workflow's Lead channel.
type leadMessage struct {
	issueID             int64
	lead, to, key, body string
}

func (r *runs) LeadMessage(_ context.Context, issueID int64, lead, to, key, body string) (executionapi.CommentResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if to == "" {
		to = "dev"
	}
	if to != "dev" && to != "rev" {
		return executionapi.CommentResult{}, erp.Invalid(erp.CommentTargetInvalid)
	}
	for _, seen := range r.messages {
		if seen.key == key {
			return executionapi.CommentResult{Disposition: "queued", Recipients: []string{to}}, nil
		}
	}
	r.messages = append(r.messages, leadMessage{
		issueID: issueID,
		lead:    lead,
		to:      to,
		key:     key,
		body:    body,
	})
	return executionapi.CommentResult{Disposition: "queued", Recipients: []string{to}}, nil
}
