package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-logr/logr"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	// SocketName is the file name of the CLI socket inside the data directory.
	SocketName = "antra-cli.sock"
	// MaxRequestBytes bounds a request body; an issue's text is at most 128 KiB.
	MaxRequestBytes       = 256 << 10
	defaultRequestTimeout = 30 * time.Second
	maxConcurrentRequests = 32
	// Unix socket paths are limited to 104 bytes on macOS, including the NUL.
	maxSocketPath = 103
)

// Records reads the application records the desktop also reads.
type Records interface {
	Projects(context.Context) ([]projectapi.Project, error)
	Issues(context.Context) ([]workapi.Issue, error)
	Agents(context.Context, models.AgentStatus) ([]teamapi.Agent, error)
	Roles(context.Context) ([]models.Role, error)
}

// Work saves issues through the same service as the desktop board.
type Work interface {
	Save(context.Context, models.Issue) (workapi.Issue, error)
	// CompleteManually is the Owner's: only an approved request reaches it.
	CompleteManually(ctx context.Context, id, version int64, reason string) (workapi.Issue, error)
}

// Comments records issue comments through the issue workflow service.
type Comments interface {
	Comment(context.Context, int64, string, string) (executionapi.CommentResult, error)
}

// Executions starts, stops and reads issue executions through the issue
// workflow service, the same service the desktop Start and Stop use.
type Executions interface {
	Start(context.Context, executionapi.StartRequest) (executionapi.Execution, error)
	Stop(context.Context, int64) (executionapi.Execution, error)
	LeadMessage(ctx context.Context, issueID int64, lead, to, key, body string) (executionapi.CommentResult, error)
	Get(context.Context, int64) (executionapi.Execution, error)
	Integrate(ctx context.Context, issueID int64, at string) ([]executionapi.IntegrationCheck, error)
}

// Conversations reads an issue's execution conversation through the
// collaboration service, the same read the desktop issue page makes.
type Conversations interface {
	Conversation(context.Context, int64, collaborationapi.ConversationQuery) (collaborationapi.ConversationPage, error)
}

// Sources resolve the application services when a request arrives, so the
// server answers "not ready" until the issue runtime has started. Notify is
// the desktop's issue change notification.
type Sources struct {
	Records  func() (Records, error)
	Work     func() (Work, error)
	Comments func() (Comments, error)
	// Executions is optional; without it the execution commands answer
	// "not ready".
	Executions func() (Executions, error)
	// Conversations is optional like Executions.
	Conversations func() (Conversations, error)
	// Documents is optional like Executions.
	Documents func() (Documents, error)
	// Memory is optional like Executions.
	Memory func() (Memory, error)
	// Objectives is optional like Executions.
	Objectives func() (Objectives, error)
	// CI is optional like Executions; without it 'evidence ci' answers
	// "not ready".
	CI func() (CI, error)
	// Confirm is optional; without it the Owner cannot be asked.
	Confirm Confirm
	Notify  func(issueID int64)
}

// SocketPath returns the CLI socket path inside the data directory.
func SocketPath(dataDir string) string { return filepath.Join(dataDir, SocketName) }

// Server serves the CLI protocol, JSON over HTTP, on a private unix socket.
type Server struct {
	socket   string
	listener net.Listener
	http     *http.Server
	grants   *Grants
	sources  Sources
	log      logr.Logger
	timeout  atomic.Int64 // nanoseconds
	slots    chan struct{}
	served   chan struct{}
	close    sync.Once
	closeErr error
	// closing ends when the server closes, so no request keeps waiting for
	// the Owner then.
	closing     context.Context
	stopWaiting context.CancelFunc
}

type handlerFunc func(ctx context.Context, call *call) (any, *Error)

type call struct {
	scope   Scope
	request *http.Request
}

// Listen removes a stale socket, binds the socket with mode 0600 inside a
// 0700 directory and starts serving.
func Listen(socket string, grants *Grants, sources Sources, log logr.Logger) (*Server, error) {
	if grants == nil || sources.Records == nil || sources.Work == nil || sources.Comments == nil {
		return nil, errors.New("the CLI server needs grants and application sources")
	}
	if len(socket) > maxSocketPath {
		return nil, fmt.Errorf("CLI socket path is longer than %d bytes", maxSocketPath)
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return nil, fmt.Errorf("create CLI socket directory: %w", err)
	}
	if err := removeStale(socket); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("listen on CLI socket: %w", err)
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("restrict CLI socket: %w", err), listener.Close())
	}
	s := &Server{
		socket:   socket,
		listener: listener,
		grants:   grants,
		sources:  sources,
		log:      log.WithName("cli"),
		slots:    make(chan struct{}, maxConcurrentRequests),
		served:   make(chan struct{}),
	}
	s.closing, s.stopWaiting = context.WithCancel(context.Background())
	s.timeout.Store(int64(defaultRequestTimeout))
	s.http = &http.Server{
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       defaultRequestTimeout,
		WriteTimeout:      defaultRequestTimeout + 5*time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		defer close(s.served)
		if err := s.http.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.log.Error(err, "serve CLI socket")
		}
	}()
	return s, nil
}

// removeStale deletes a socket left by an earlier run. It refuses to remove
// a regular file or a socket another process still serves.
func removeStale(socket string) error {
	info, err := os.Lstat(socket)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect CLI socket: %w", err)
	}
	if info.Mode().Type() != os.ModeSocket {
		return fmt.Errorf("%s exists and is not a socket", socket)
	}
	if conn, err := net.DialTimeout("unix", socket, time.Second); err == nil {
		_ = conn.Close()
		return errors.New("another Antra instance serves the CLI socket")
	}
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale CLI socket: %w", err)
	}
	return nil
}

// Socket is the path the server listens on.
func (s *Server) Socket() string { return s.socket }

// Close stops accepting requests, waits for running requests until ctx ends,
// then removes the socket. It is safe to call more than once.
func (s *Server) Close(ctx context.Context) error {
	s.close.Do(func() {
		s.stopWaiting()
		err := s.http.Shutdown(ctx)
		if err != nil {
			err = errors.Join(err, s.http.Close())
		}
		<-s.served
		if removeErr := os.Remove(s.socket); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, removeErr)
		}
		s.closeErr = err
	})
	return s.closeErr
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /v1/issues", s.handle("issue.list", s.listIssues))
	mux.Handle("GET /v1/issues/{ref}", s.handle("issue.get", s.getIssue))
	mux.Handle("POST /v1/issues", s.handle("issue.create", s.createIssue))
	mux.Handle("PATCH /v1/issues/{ref}", s.handle("issue.update", s.updateIssue))
	mux.Handle("PUT /v1/issues/{ref}/assignee", s.handle("issue.assign", s.assignIssue))
	mux.Handle("POST /v1/issues/{ref}/comments", s.handle("issue.comment", s.commentIssue))
	mux.Handle("POST /v1/issues/{ref}/start", s.handle("issue.start", s.startIssue))
	mux.Handle("POST /v1/issues/{ref}/integrate", s.handle("issue.integrate", s.integrateIssue))
	mux.Handle("POST /v1/issues/{ref}/stop", s.handle("issue.stop", s.stopIssue))
	mux.Handle("POST /v1/issues/{ref}/message", s.handle("issue.message", s.messageIssue))
	mux.Handle("GET /v1/issues/{ref}/execution", s.handle("issue.execution", s.issueExecution))
	mux.Handle("GET /v1/issues/{ref}/conversation", s.handle("issue.conversation", s.issueConversation))
	mux.Handle("GET /v1/projects", s.handle("project.list", s.listProjects))
	mux.Handle("GET /v1/projects/{ref}", s.handle("project.get", s.getProject))
	mux.Handle("GET /v1/agents", s.handle("agent.list", s.listAgents))
	mux.Handle("GET /v1/agents/{ref}", s.handle("agent.get", s.getAgent))
	mux.Handle("GET /v1/roles", s.handle("role.list", s.listRoles))
	mux.Handle("GET /v1/roles/{ref}", s.handle("role.get", s.getRole))
	mux.Handle("GET /v1/objectives", s.handle("objective.list", s.listObjectives))
	mux.Handle("POST /v1/objectives", s.handle("objective.create", s.createObjective))
	mux.Handle("GET /v1/objectives/{ref}", s.handle("objective.get", s.getObjective))
	mux.Handle("PATCH /v1/objectives/{ref}", s.handle("objective.update", s.updateObjective))
	mux.Handle("GET /v1/objectives/{ref}/status", s.handle("objective.status", s.getObjectiveStatus))
	mux.Handle("POST /v1/objectives/{ref}/orchestration", s.handle("objective.control", s.controlObjective))
	mux.Handle("PUT /v1/objectives/{ref}/issues/{issue}", s.handle("objective.link", s.linkObjectiveIssue))
	mux.Handle("PUT /v1/objectives/{ref}/documents/{document}", s.handle("objective.attach", s.attachDocument))
	mux.Handle("GET /v1/documents", s.handle("documents.list", s.listDocuments))
	mux.Handle("GET /v1/memory", s.handle("memory.read", s.readMemory))
	mux.Handle("POST /v1/documents", s.handle("documents.create", s.createDocument))
	mux.Handle("GET /v1/documents/{ref}", s.handle("documents.get", s.getDocument))
	mux.Handle("POST /v1/documents/{ref}/revisions", s.handle("documents.update", s.updateDocument))
	mux.Handle("PUT /v1/documents/{ref}/issues/{issue}", s.handle("documents.link", s.linkPlanIssue))
	mux.Handle("POST /v1/documents/{ref}/pause", s.handle("documents.pause", s.pausePlan))
	mux.Handle("GET /v1/documents/{ref}/status", s.handle("documents.status", s.planStatus))
	mux.Handle("GET /v1/documents/{ref}/evidence", s.handle("evidence.list", s.listEvidence))
	mux.Handle("GET /v1/documents/{ref}/evidence/{key}", s.handle("evidence.get", s.getEvidence))
	mux.Handle("POST /v1/documents/{ref}/evidence", s.handle("evidence.add", s.addEvidence))
	mux.Handle("POST /v1/documents/{ref}/evidence/ci", s.handle("evidence.ci", s.addCI))
	// Only a screenshot carries an image, so only this route takes a larger body.
	mux.Handle("POST /v1/documents/{ref}/evidence/screenshot", s.handleLimited(MaxScreenshotRequestBytes, "evidence.screenshot", s.addScreenshot))
	mux.Handle("POST /v1/owner/requests", s.serve(MaxRequestBytes, ownerWait, "owner.request", s.requestOwner))
	mux.Handle("GET /v1/document-templates", s.handle("documents.templates", s.documentTemplates))
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, failure(CodeNotFound, "unknown CLI operation"))
	})
	return mux
}

// handle authenticates the bearer token, bounds the request and attributes
// every write it makes to the runtime actor, never to the human Owner.
func (s *Server) handle(operation string, next handlerFunc) http.Handler {
	return s.handleLimited(MaxRequestBytes, operation, next)
}

// handleLimited is handle with its own bound on the request body.
func (s *Server) handleLimited(limit int64, operation string, next handlerFunc) http.Handler {
	return s.serve(limit, 0, operation, next)
}

// serve is handle with its own bound on the request body and, when wait is
// set, on the time: a request that waits for the Owner outlasts the others.
func (s *Server) serve(limit int64, wait time.Duration, operation string, next handlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		defer func() {
			if recover() != nil {
				s.log.Error(errors.New("panic"), "recovered CLI request panic", "operation", operation, "stack", string(debug.Stack()))
				writeError(w, failure(CodeInternal, "internal error"))
			}
		}()
		scope, err := s.authenticate(r)
		if err != nil {
			s.log.Info("refused CLI request", "operation", operation, "reason", "unauthorized")
			writeError(w, failure(CodeUnauthorized, "the CLI token is missing, unknown, revoked or expired"))
			return
		}
		timeout := time.Duration(s.timeout.Load())
		if wait > 0 {
			timeout = wait
			if err := s.extend(w, wait); err != nil {
				s.log.Error(err, "extend CLI request deadlines", "operation", operation)
				writeError(w, failure(CodeInternal, "internal error"))
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		if wait > 0 {
			defer context.AfterFunc(s.closing, cancel)()
		}
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-ctx.Done():
			writeError(w, failure(CodeTimeout, "the Antra CLI server is busy"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		ctx = models.WithActor(ctx, models.ActorRuntime)
		result, failed := next(ctx, &call{scope: scope, request: r.WithContext(ctx)})
		if ctx.Err() != nil && (failed == nil || failed.Code == CodeInternal) {
			failed = failure(CodeTimeout, "the request did not finish in time")
		}
		outcome := "ok"
		if failed != nil {
			outcome = failed.Code
		}
		s.log.Info("CLI request", "operation", operation, "agent_id", scope.AgentID, "agent", scope.AgentName,
			"label", scope.Label, "grant_project_id", scope.ProjectID, "outcome", outcome, "elapsed", time.Since(started))
		if failed != nil {
			writeError(w, failed)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

// extend moves the connection's deadlines, which are set for short requests:
// past the read deadline the server would take the caller for gone.
func (s *Server) extend(w http.ResponseWriter, wait time.Duration) error {
	control, until := http.NewResponseController(w), time.Now().Add(wait+defaultRequestTimeout)
	return errors.Join(control.SetReadDeadline(until), control.SetWriteDeadline(until))
}

func (s *Server) authenticate(r *http.Request) (Scope, error) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return Scope{}, errUnauthorized
	}
	token, ok := strings.CutPrefix(values[0], "Bearer ")
	if !ok {
		return Scope{}, errUnauthorized
	}
	return s.grants.Resolve(strings.TrimSpace(token))
}

func (s *Server) records() (Records, *Error) {
	records, err := s.sources.Records()
	if err != nil || records == nil {
		return nil, notReady()
	}
	return records, nil
}

func (s *Server) work() (Work, *Error) {
	work, err := s.sources.Work()
	if err != nil || work == nil {
		return nil, notReady()
	}
	return work, nil
}

func (s *Server) comments() (Comments, *Error) {
	comments, err := s.sources.Comments()
	if err != nil || comments == nil {
		return nil, notReady()
	}
	return comments, nil
}

func (s *Server) executions() (Executions, *Error) {
	if s.sources.Executions == nil {
		return nil, notReady()
	}
	executions, err := s.sources.Executions()
	if err != nil || executions == nil {
		return nil, notReady()
	}
	return executions, nil
}

func (s *Server) conversations() (Conversations, *Error) {
	if s.sources.Conversations == nil {
		return nil, notReady()
	}
	conversations, err := s.sources.Conversations()
	if err != nil || conversations == nil {
		return nil, notReady()
	}
	return conversations, nil
}

func (s *Server) notify(issueID int64) {
	if s.sources.Notify != nil {
		s.sources.Notify(issueID)
	}
}

func notReady() *Error {
	return failure(CodeNotReady, "the Antra runtime is not ready yet; retry shortly")
}
