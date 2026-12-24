package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
)

const (
	defaultConversationLimit = 20
	maxConversationLimit     = 200
	// plainBodyLimit bounds one message body in plain output; --json carries
	// the whole body.
	plainBodyLimit = 4000
)

// ConversationView is one page of an issue's execution conversation: the
// newest messages first selected, then listed oldest first.
type ConversationView struct {
	Issue    string                `json:"issue"`
	Attempt  int                   `json:"attempt"`
	Attempts []int                 `json:"attempts"`
	Messages []ConversationMessage `json:"messages"`
	HasMore  bool                  `json:"has_more"`
}

// ConversationMessage is one message: a handoff, a review with its verdict
// and findings, or text between the agents and the Director.
type ConversationMessage struct {
	ID        int64     `json:"id"`
	Attempt   int       `json:"attempt"`
	Type      string    `json:"type"`
	Verdict   string    `json:"verdict,omitempty"`
	Sender    string    `json:"sender"`
	Duty      string    `json:"duty,omitempty"`
	Recipient string    `json:"recipient,omitempty"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

var conversationCommand = command{
	name:    "conversation",
	summary: "Read the issue's execution conversation: handoffs, reviews and messages (Lead only)",
	usage:   "antra issue conversation <id|key> [--attempt <n>] [--limit <n>] [--before <message id>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		var attempt, limit int
		var before int64
		fs.IntVar(&attempt, "attempt", 0, "attempt number; 0 means every attempt")
		fs.IntVar(&limit, "limit", defaultConversationLimit, fmt.Sprintf("newest messages to show, at most %d", maxConversationLimit))
		fs.Int64Var(&before, "before", 0, "show messages older than this message id")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			if attempt < 0 || before < 0 || limit < 1 || limit > maxConversationLimit {
				return nil, nil, failure(CodeUsage, fmt.Sprintf("--attempt and --before must not be negative and --limit must be 1 to %d", maxConversationLimit))
			}
			result, err := client.IssueConversation(ctx, args[0], attempt, limit, before)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printConversation(w, result) }, nil
		}
	},
}

// IssueConversation reads one page of the issue's execution conversation.
func (c *Client) IssueConversation(ctx context.Context, ref string, attempt, limit int, before int64) (ConversationView, error) {
	query := url.Values{}
	query.Set("attempt", strconv.Itoa(attempt))
	query.Set("limit", strconv.Itoa(limit))
	query.Set("before", strconv.FormatInt(before, 10))
	var result ConversationView
	err := c.do(ctx, http.MethodGet, issuePath(ref)+"/conversation", query, nil, &result)
	return result, err
}

func (s *Server) issueConversation(ctx context.Context, c *call) (any, *Error) {
	values := c.request.URL.Query()
	attempt, errA := strconv.Atoi(values.Get("attempt"))
	limit, errL := strconv.Atoi(values.Get("limit"))
	before, errB := strconv.ParseInt(values.Get("before"), 10, 64)
	if errA != nil || errL != nil || errB != nil || attempt < 0 || before < 0 || limit < 1 || limit > maxConversationLimit {
		return nil, failure(CodeInvalid, fmt.Sprintf("attempt and before must be non-negative integers and limit 1 to %d", maxConversationLimit))
	}
	records, issue, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	if _, failed := requireLead(ctx, records, c.scope, "read an execution conversation"); failed != nil {
		return nil, failed
	}
	conversations, failed := s.conversations()
	if failed != nil {
		return nil, failed
	}
	page, err := conversations.Conversation(ctx, issue.ProjectID, collaborationapi.ConversationQuery{
		IssueID: issue.ID, AttemptNumber: attempt, BeforeID: before, Limit: limit,
	})
	if err != nil {
		return nil, serviceError(err)
	}
	view := ConversationView{Issue: issue.Key, Attempt: page.AttemptNumber, HasMore: page.HasMore,
		Attempts: make([]int, 0, len(page.Attempts)), Messages: make([]ConversationMessage, 0, len(page.Messages))}
	for _, a := range page.Attempts {
		view.Attempts = append(view.Attempts, a.Number)
	}
	for _, m := range page.Messages {
		sender := m.Sender
		if m.SenderName != "" {
			sender = m.SenderName + " (" + m.Sender + ")"
		}
		view.Messages = append(view.Messages, ConversationMessage{
			ID: m.ID, Attempt: m.AttemptNumber, Type: string(m.Type), Verdict: string(m.Verdict), Sender: sender,
			Duty: m.SenderDuty, Recipient: m.Recipient, Body: m.Content, CreatedAt: m.CreatedAt,
		})
	}
	return view, nil
}

func printConversation(w io.Writer, v ConversationView) {
	scope := "every attempt"
	if v.Attempt > 0 {
		scope = "attempt " + strconv.Itoa(v.Attempt)
	}
	fmt.Fprintf(w, "%s  %s of %v, %d messages", v.Issue, scope, v.Attempts, len(v.Messages))
	if v.HasMore && len(v.Messages) > 0 {
		fmt.Fprintf(w, " (older: --before %d)", v.Messages[0].ID)
	}
	fmt.Fprintln(w)
	for _, m := range v.Messages {
		fmt.Fprintf(w, "\n#%d %s %s", m.ID, m.CreatedAt.UTC().Format(time.RFC3339), m.Type)
		if m.Verdict != "" {
			fmt.Fprintf(w, " %s", m.Verdict)
		}
		fmt.Fprintf(w, " from %s", m.Sender)
		if m.Duty != "" {
			fmt.Fprintf(w, " [%s]", strings.ToLower(m.Duty))
		}
		if m.Recipient != "" {
			fmt.Fprintf(w, " to %s", m.Recipient)
		}
		body := m.Body
		if len(body) > plainBodyLimit {
			body = body[:plainBodyLimit] + "\n[truncated; use --json for the whole message]"
		}
		fmt.Fprintf(w, "\n%s\n", body)
	}
}
