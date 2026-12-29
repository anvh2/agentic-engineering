package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/google/uuid"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
)

// MessageRequest sends a Lead message into the issue's execution. Key is an
// idempotency key (a UUID); a retried request with the same key stores one
// message. To names the agent of the execution; the assignee when empty.
type MessageRequest struct {
	Body string `json:"body"`
	To   string `json:"to,omitempty"`
	Key  string `json:"key,omitempty"`
}

// MessageResult is the response of issue message.
type MessageResult struct {
	Issue       string   `json:"issue"`
	Disposition string   `json:"disposition"`
	Recipients  []string `json:"recipients"`
}

var messageCommand = command{
	name:    "message",
	summary: "Send a labelled Lead message into the running or reviewed execution (Lead only); it carries no Director authority",
	usage:   "antra issue message <id|key> --body <text> [--to <username>] [--key <uuid>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		var req MessageRequest
		fs.StringVar(&req.Body, "body", "", "message text, at most 16 KiB (required)")
		fs.StringVar(&req.To, "to", "", "username of the execution's agent to message; the assignee when empty")
		fs.StringVar(&req.Key, "key", "", "idempotency key (UUID) to make a retry safe; generated when empty")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(req.Body) == "" {
				return nil, nil, failure(CodeUsage, "--body is required")
			}
			if req.Key == "" {
				req.Key = uuid.NewString()
			}
			result, err := client.MessageIssue(ctx, args[0], req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) {
				fmt.Fprintf(w, "Message to %s on %s: %s\n", strings.Join(result.Recipients, ", "), result.Issue, result.Disposition)
			}, nil
		}
	},
}

// MessageIssue sends a Lead message into the issue's execution.
func (c *Client) MessageIssue(ctx context.Context, ref string, req MessageRequest) (MessageResult, error) {
	var result MessageResult
	err := c.do(ctx, http.MethodPost, issuePath(ref)+"/message", nil, req, &result)
	return result, err
}

func (s *Server) messageIssue(ctx context.Context, c *call) (any, *Error) {
	var req MessageRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > collaborationapi.MaxMessageBytes {
		return nil, failure(CodeInvalid, "body must hold 1 to 16384 bytes")
	}
	if req.Key == "" {
		req.Key = uuid.NewString()
	}
	if parsed, err := uuid.Parse(req.Key); err != nil || parsed.String() != req.Key {
		return nil, failure(CodeInvalid, "key must be a lower-case UUID")
	}
	issue, lead, executions, failed := s.leadControl(ctx, c, "message an execution")
	if failed != nil {
		return nil, failed
	}
	result, err := executions.LeadMessage(ctx, issue.ID, lead.Username, strings.TrimSpace(req.To), req.Key, body)
	if err != nil {
		return nil, serviceError(err)
	}
	s.notify(issue.ID)
	return MessageResult{Issue: issue.Key, Disposition: result.Disposition, Recipients: result.Recipients}, nil
}
