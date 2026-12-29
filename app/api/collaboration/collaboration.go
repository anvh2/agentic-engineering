package collaboration

import (
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	HandoffKeyPrefix = "handoff-"
	ReviewKeyPrefix  = "review-"
	AfterUnread      = int64(-1)
)

const (
	MaxMessageBytes        = 16 << 10
	MaxSummaryBytes        = 4 << 10
	MaxIdempotencyKeyBytes = 128
	DefaultReadLimit       = 50
	MaxReadLimit           = 200
	MaxReadPageBytes       = 64 << 10
)

type Message struct {
	models.Message
	AttemptNumber int    `json:"attempt_number"`
	SenderName    string `json:"sender_name,omitempty"`
	SenderHarness string `json:"sender_harness,omitempty"`
	SenderDuty    string `json:"sender_duty,omitempty"`
}

type Attempt struct {
	Number        int   `json:"number"`
	Messages      int   `json:"messages"`
	LastMessageID int64 `json:"last_message_id"`
}

type ConversationQuery struct {
	IssueID       int64 `json:"issue_id"`
	AttemptNumber int   `json:"attempt_number"`
	BeforeID      int64 `json:"before_id"`
	Limit         int   `json:"limit"`
}

type ConversationPage struct {
	IssueID       int64     `json:"issue_id"`
	AttemptNumber int       `json:"attempt_number"`
	Attempts      []Attempt `json:"attempts"`
	Messages      []Message `json:"messages"`
	HasMore       bool      `json:"has_more"`
}

type ChatEntry struct {
	Message models.Message `json:"message"`
	Usage   *models.Usage  `json:"usage,omitempty"`
}

type MessagePage struct {
	Messages    []models.Message `json:"messages"`
	NextAfterID int64            `json:"next_after_id"`
	HasMore     bool             `json:"has_more"`
}

type SendMessageInput struct {
	To             string `json:"to"`
	Body           string `json:"body"`
	IdempotencyKey string `json:"idempotency_key"`
}

// HandoffInput is a change handed over for review. TurnID is the turn that
// made it, or 0 when the execution took the change over from an earlier one.
type HandoffInput struct {
	ExecutionID int64  `json:"execution_id"`
	AttemptID   int64  `json:"attempt_id"`
	TurnID      int64  `json:"turn_id"`
	Reviewer    string `json:"reviewer"`
	Body        string `json:"body"`
}

type SubmitReviewInput struct {
	Verdict      models.ReviewVerdict   `json:"verdict"`
	Summary      string                 `json:"summary"`
	Verification string                 `json:"verification"`
	Findings     []models.ReviewFinding `json:"findings,omitempty"`
}

type ChatUsageRow struct {
	Harness models.Harness `json:"harness"`
	Replies int64          `json:"replies"`
	// TokenReplies counts the replies that reported token counts; the token
	// sums cover only those replies.
	TokenReplies int64 `json:"token_replies"`
	Input        int64 `json:"input"`
	CacheRead    int64 `json:"cache_read"`
	CacheWrite   int64 `json:"cache_write"`
	Output       int64 `json:"output"`
	CostReplies  int64 `json:"cost_replies"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

// ChatTraceRow summarizes one direct conversation for the trace explorer.
// Times come from the stored messages; usage sums only replies that recorded
// usage, and Recorded says how many did.
type ChatTraceRow struct {
	ConversationID int64                       `json:"conversation_id"`
	ProjectID      *int64                      `json:"project_id"`
	AgentID        int64                       `json:"agent_id"`
	Metadata       models.ConversationMetadata `json:"metadata" gorm:"serializer:json"`
	StartedAt      time.Time                   `json:"started_at"`
	EndedAt        time.Time                   `json:"ended_at"`
	Prompts        int64                       `json:"prompts"`
	Replies        int64                       `json:"replies"`
	Recorded       int64                       `json:"recorded"`
	Input          *int64                      `json:"input"`
	CacheRead      *int64                      `json:"cache_read"`
	CacheWrite     *int64                      `json:"cache_write"`
	Output         *int64                      `json:"output"`
	Reasoning      *int64                      `json:"reasoning"`
	CostReplies    int64                       `json:"cost_replies"`
	CostMicroUSD   *int64                      `json:"cost_micro_usd"`
	Agent          string                      `json:"agent"`
	Harness        string                      `json:"harness"`
}
