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

// CommentRequest adds a comment. Key is an idempotency key (a UUID); a
// retried request with the same key and body records the comment once.
type CommentRequest struct {
	Body string `json:"body"`
	Key  string `json:"key,omitempty"`
}

// CommentResult is the response of issue comment.
type CommentResult struct {
	Issue       string      `json:"issue"`
	Status      string      `json:"status"`
	Comment     CommentView `json:"comment"`
	Disposition string      `json:"disposition"`
}

var commentCommand = command{
	name:    "comment",
	summary: "Comment on an issue as the agent; agent comments are recorded, never delivered as the Director's",
	usage:   "antra issue comment <id|key> --body <text> [--key <uuid>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		var req CommentRequest
		fs.StringVar(&req.Body, "body", "", "comment text, at most 16 KiB (required)")
		fs.StringVar(&req.Key, "key", "", "idempotency key (UUID) to make a retry safe; generated when empty")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(req.Body) == "" {
				return nil, nil, failure(CodeUsage, "--body is required")
			}
			if req.Key == "" {
				req.Key = uuid.NewString()
			}
			result, err := client.CommentIssue(ctx, args[0], req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) {
				if result.Status == "DONE" {
					fmt.Fprintf(w, "Comment recorded on %s (comment %d); issue stays Done\n", result.Issue, result.Comment.ID)
					return
				}
				fmt.Fprintf(w, "Commented on %s (comment %d)\n", result.Issue, result.Comment.ID)
			}, nil
		}
	},
}

// CommentIssue records a comment through the issue workflow service.
func (c *Client) CommentIssue(ctx context.Context, ref string, req CommentRequest) (CommentResult, error) {
	var result CommentResult
	err := c.do(ctx, http.MethodPost, issuePath(ref)+"/comments", nil, req, &result)
	return result, err
}

func (s *Server) commentIssue(ctx context.Context, c *call) (any, *Error) {
	var req CommentRequest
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
	records, issue, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	comments, failed := s.comments()
	if failed != nil {
		return nil, failed
	}
	result, err := comments.Comment(ctx, issue.ID, req.Key, body)
	if err != nil {
		return nil, serviceError(err)
	}
	s.notify(issue.ID)
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	saved, failed := findIssue(issues, issue.Key, c.scope)
	if failed != nil {
		return nil, failed
	}
	out := CommentResult{Issue: saved.Key, Status: string(saved.Status), Disposition: result.Disposition}
	for _, comment := range saved.Comments {
		if comment.Key != nil && *comment.Key == req.Key {
			out.Comment = commentView(comment)
		}
	}
	return out, nil
}
