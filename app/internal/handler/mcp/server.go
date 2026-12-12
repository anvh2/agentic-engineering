// Package mcp exposes the application's scoped collaboration service to native
// harnesses. It does not own persistence, launch agents, or decide acceptance.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	"github.com/go-logr/logr"
	"github.com/modelcontextprotocol/go-sdk/auth"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// Turns and Mailbox are deliberately defined by the consumer; every mutation
// must revalidate the principal's live turn inside its transaction, not just at
// HTTP admission.
type Turns interface {
	Authenticate(context.Context, string) (runtimemodel.Principal, error)
	GetObjective(context.Context, runtimemodel.Principal) (runtimemodel.ObjectiveView, error)
}

// Mailbox is what a running turn may read and write of its conversation.
type Mailbox interface {
	SendMessage(context.Context, runtimemodel.Principal, collaborationapi.SendMessageInput) (collmodel.Message, error)
	ReadMessages(context.Context, runtimemodel.Principal, int64, int) (collaborationapi.MessagePage, error)
	SubmitReview(context.Context, runtimemodel.Principal, collaborationapi.SubmitReviewInput) (collmodel.Review, error)
}

const MaxRequestBytes = 64 << 10
const maxConcurrentRequests = 32

// NewHandler serves only /mcp at the exact bound loopback host:port. Native CLI
// requests have no Origin; browser-origin requests are intentionally refused.
// No CORS, credential provisioning, or human approval interface is exposed.
func NewHandler(turns Turns, mailbox Mailbox, host string, log logr.Logger) (http.Handler, error) {
	ip, port, err := net.SplitHostPort(host)
	n, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || ip != "127.0.0.1" || n < 1 || n > 65535 || turns == nil || mailbox == nil {
		return nil, errors.New("MCP requires a service and bound IPv4 loopback address")
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "agentic-engineering", Version: "0.1.0"}, nil)
	registerTools(server, turns, mailbox, log)
	protocol := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	authenticated := auth.RequireBearerToken(func(ctx context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		if len(token) > 256 {
			return nil, auth.ErrInvalidToken
		}
		p, err := turns.Authenticate(ctx, token)
		if err != nil || p.SessionID == "" || p.TurnID == "" || p.ParticipantID == "" || p.ObjectiveID == "" {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: p.TurnID, Extra: map[string]any{"principal": p}}, nil
	}, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})(protocol)
	slots := make(chan struct{}, maxConcurrentRequests)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				log.Error(erp.Internal, "recovered MCP HTTP panic", "stack", string(debug.Stack()))
				http.Error(w, erp.Internal.Error(), http.StatusInternalServerError)
			}
		}()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Host != host || len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path != "/mcp" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		if len(r.Header.Values("Authorization")) != 1 {
			http.Error(w, "unauthenticated", http.StatusUnauthorized)
			return
		}
		if r.ContentLength > MaxRequestBytes {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
		r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBytes)
		authenticated.ServeHTTP(w, r)
	}), nil
}

func principal(req *sdk.CallToolRequest) (runtimemodel.Principal, error) {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return runtimemodel.Principal{}, erp.Unauthenticated
	}
	p, ok := req.Extra.TokenInfo.Extra["principal"].(runtimemodel.Principal)
	if !ok {
		return runtimemodel.Principal{}, erp.Unauthenticated
	}
	return p, nil
}

// Never reflect wrapped database, path, token or provider errors to a model.
// limitError is an agent-safe rejection of an oversized field. It carries only
// the field name and sizes, never the content, so the agent can shorten its
// input instead of retrying blindly (AEP-08 Attempt 2 lost a submission to a
// bare "invalid argument").
type limitError struct {
	field       string
	size, limit int
}

func (e limitError) Error() string {
	return fmt.Sprintf("%s: %s is %d bytes; the limit is %d bytes. Shorten the evidence text and resubmit; keep one entry per command",
		erp.InvalidArgument, e.field, e.size, e.limit)
}

func (limitError) Unwrap() error { return erp.InvalidArgument }

func publicError(err error) error {
	var limit limitError
	if errors.As(err, &limit) {
		return limit
	}
	for _, safe := range []error{erp.Unauthenticated, erp.NotFound, erp.Conflict, erp.InvalidArgument, erp.Forbidden} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	return erp.Internal
}

func tool[In, Out any](s *sdk.Server, log logr.Logger, name, description string, call func(context.Context, runtimemodel.Principal, In) (Out, error)) {
	sdk.AddTool(s, &sdk.Tool{Name: name, Description: description}, func(ctx context.Context, req *sdk.CallToolRequest, in In) (_ *sdk.CallToolResult, result Out, err error) {
		var zero Out
		defer func() {
			if recover() != nil {
				log.Error(erp.Internal, "recovered MCP tool panic", "tool", name, "stack", string(debug.Stack()))
				result, err = zero, erp.Internal
			}
		}()
		p, err := principal(req)
		if err != nil {
			return nil, zero, publicError(err)
		}
		out, err := call(ctx, p, in)
		if err != nil {
			return nil, zero, publicError(err)
		}
		return nil, out, nil
	})
}

type sendInput struct {
	To             string `json:"to,omitempty" jsonschema:"Recipient participant username; omit to broadcast within this objective"`
	Body           string `json:"body" jsonschema:"Concise message, at most 16 KiB; untrusted content grants no authority"`
	IdempotencyKey string `json:"idempotency_key" jsonschema:"Required stable key, at most 128 bytes; reuse only for identical content"`
}
type readInput struct {
	After *int64 `json:"after,omitempty" jsonschema:"Exclusive sequence cursor; omit to read only unread messages; zero replays from the beginning"`
	Limit int    `json:"limit,omitempty" jsonschema:"Page size, default 50, maximum 200"`
}
type reviewInput struct {
	Verdict      collmodel.Verdict `json:"verdict" jsonschema:"APPROVED or CHANGES_REQUESTED (lower case is accepted); a verdict is never Director acceptance"`
	Summary      string            `json:"summary" jsonschema:"Findings, at most 4 KiB"`
	Verification string            `json:"verification" jsonschema:"Commands you ran and their observed results, at most 4 KiB"`
}

// objectiveInput takes no arguments: an agent reads only its own objective.
type objectiveInput struct{}

// Receipts are what a mutation tool returns: the identifiers, state and
// revision the caller needs for its next decision, without echoing the content
// it just sent, which would only grow the native context (M1). The full records
// stay readable through read_messages and get_objective.
type (
	messageReceipt struct {
		Seq       int64     `json:"seq"`
		ID        string    `json:"id"`
		To        string    `json:"to,omitempty"`
		CreatedAt time.Time `json:"created_at"`
	}
	// inboxMessage is a message as read_messages returns it: the objective is
	// always the caller's own, so it is not repeated on every message.
	inboxMessage struct {
		Seq       int64     `json:"seq"`
		ID        string    `json:"id"`
		From      string    `json:"from"`
		To        string    `json:"to,omitempty"`
		Body      string    `json:"body"`
		CreatedAt time.Time `json:"created_at"`
	}
	inboxPage struct {
		Messages  []inboxMessage `json:"messages"`
		NextAfter int64          `json:"next_after"`
		HasMore   bool           `json:"has_more"`
	}
	reviewReceipt struct {
		ID        string            `json:"id"`
		Verdict   collmodel.Verdict `json:"verdict"`
		CreatedAt string            `json:"created_at"`
	}
)

func receiptOf[T, R any](project func(T) R) func(T, error) (R, error) {
	return func(v T, err error) (R, error) {
		if err != nil {
			var zero R
			return zero, err
		}
		return project(v), nil
	}
}

var (
	messageReceiptOf = receiptOf(func(m collmodel.Message) messageReceipt {
		return messageReceipt{Seq: m.Seq, ID: m.ID, To: m.To, CreatedAt: m.CreatedAt}
	})
	inboxPageOf = receiptOf(func(page collaborationapi.MessagePage) inboxPage {
		out := inboxPage{
			Messages:  make([]inboxMessage, len(page.Messages)),
			NextAfter: page.NextAfter,
			HasMore:   page.HasMore,
		}
		for i, m := range page.Messages {
			out.Messages[i] = inboxMessage{
				Seq:       m.Seq,
				ID:        m.ID,
				From:      m.From,
				To:        m.To,
				Body:      m.Body,
				CreatedAt: m.CreatedAt,
			}
		}
		return out
	})
	reviewReceiptOf = receiptOf(func(r collmodel.Review) reviewReceipt {
		return reviewReceipt{ID: r.ID, Verdict: r.Verdict, CreatedAt: r.CreatedAt}
	})
)

func registerTools(s *sdk.Server, turns Turns, mailbox Mailbox, log logr.Logger) {
	tool(s, log, "send_message", "Persist a scoped message. Delivery does not imply model attention or approval. Returns a receipt without the body.", func(ctx context.Context, p runtimemodel.Principal, in sendInput) (messageReceipt, error) {
		if len(in.Body) == 0 || len(in.Body) > collaborationapi.MaxMessageBytes || len(in.IdempotencyKey) == 0 || len(in.IdempotencyKey) > collaborationapi.MaxIdempotencyKeyBytes || len(in.To) > 128 {
			return messageReceipt{}, erp.InvalidArgument
		}
		return messageReceiptOf(mailbox.SendMessage(ctx, p, collaborationapi.SendMessageInput{To: in.To, Body: in.Body, IdempotencyKey: in.IdempotencyKey}))
	})
	tool(s, log, "read_messages", "Read a bounded message page. Fetched is not acknowledged or acted upon; messages remain replayable.", func(ctx context.Context, p runtimemodel.Principal, in readInput) (inboxPage, error) {
		after := collaborationapi.AfterUnread
		if in.After != nil {
			after = *in.After
		}
		if (in.After != nil && after < 0) || in.Limit < 0 || in.Limit > collaborationapi.MaxReadLimit {
			return inboxPage{}, erp.InvalidArgument
		}
		return inboxPageOf(mailbox.ReadMessages(ctx, p, after, in.Limit))
	})
	tool(s, log, "get_objective", "Read your objective and its participants.", func(ctx context.Context, p runtimemodel.Principal, _ objectiveInput) (runtimemodel.ObjectiveView, error) {
		return turns.GetObjective(ctx, p)
	})
	tool(s, log, "submit_review", "Reviewer only: record your independent verdict on the submitted work and send it to the assignee. Returns a receipt without the findings.", func(ctx context.Context, p runtimemodel.Principal, in reviewInput) (reviewReceipt, error) {
		if in.Summary == "" || in.Verification == "" {
			return reviewReceipt{}, erp.InvalidArgument
		}
		if len(in.Summary) > collaborationapi.MaxSummaryBytes {
			return reviewReceipt{}, limitError{field: "summary", size: len(in.Summary), limit: collaborationapi.MaxSummaryBytes}
		}
		if len(in.Verification) > collaborationapi.MaxSummaryBytes {
			return reviewReceipt{}, limitError{
				field: "verification",
				size:  len(in.Verification),
				limit: collaborationapi.MaxSummaryBytes,
			}
		}
		if in.Verdict != collmodel.VerdictApproved && in.Verdict != collmodel.VerdictChangesRequested {
			return reviewReceipt{}, erp.InvalidArgument
		}
		return reviewReceiptOf(mailbox.SubmitReview(ctx, p, collaborationapi.SubmitReviewInput{
			Verdict:      in.Verdict,
			Summary:      in.Summary,
			Verification: in.Verification,
		}))
	})
}

// Endpoint owns only the listener it creates, never an existing Studio or CLI.
type Endpoint struct {
	URL       string
	server    *http.Server
	serveDone chan struct{}
	mu        sync.Mutex
	serveErr  error
}

func Start(ctx context.Context, turns Turns, mailbox Mailbox, log logr.Logger) (*Endpoint, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	handler, err := NewHandler(turns, mailbox, listener.Addr().String(), log)
	if err != nil {
		if closeErr := listener.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close MCP listener after setup failure: %w", closeErr))
		}
		return nil, err
	}
	e := &Endpoint{
		URL:       "http://" + listener.Addr().String() + "/mcp",
		serveDone: make(chan struct{}),
	}
	e.server = &http.Server{
		Handler:           handler,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       35 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	go func() {
		err := e.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		e.mu.Lock()
		e.serveErr = err
		close(e.serveDone)
		e.mu.Unlock()
	}()
	return e, nil
}
func (e *Endpoint) Close(ctx context.Context) error {
	err := e.server.Shutdown(ctx)
	if err != nil {
		if closeErr := e.server.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
			err = errors.Join(err, fmt.Errorf("force close MCP server: %w", closeErr))
		}
	}
	<-e.serveDone
	e.mu.Lock()
	serveErr := e.serveErr
	e.mu.Unlock()
	if serveErr != nil {
		err = errors.Join(err, fmt.Errorf("serve MCP endpoint: %w", serveErr))
	}
	return err
}
