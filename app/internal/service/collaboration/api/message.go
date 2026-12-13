package collaboration

import (
	"time"

	collaborationmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

type MessagePage struct {
	Messages  []Message `json:"messages"`
	NextAfter int64     `json:"next_after"`
	HasMore   bool      `json:"has_more"`
}

type SendMessageInput struct {
	To             string
	Body           string
	IdempotencyKey string
}

const AfterUnread int64 = -1

type Message struct {
	Seq         int64     `json:"seq"`
	ID          string    `json:"id"`
	ObjectiveID string    `json:"objective_id"`
	From        string    `json:"from"`
	To          string    `json:"to,omitempty"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

type Review struct {
	ID           string                     `json:"id"`
	ObjectiveID  string                     `json:"objective_id"`
	Reviewer     string                     `json:"reviewer"`
	TurnID       string                     `json:"turn_id"`
	Verdict      collaborationmodel.Verdict `json:"verdict"`
	Summary      string                     `json:"summary"`
	Verification string                     `json:"verification"`
	CreatedAt    string                     `json:"created_at"`
}

type ConversationQuery struct {
	IssueUID  string
	Attempt   int
	BeforeSeq int64
	Limit     int
}

type ConversationMessage struct {
	Attempt     int                                  `json:"attempt"`
	Seq         int64                                `json:"seq"`
	From        string                               `json:"from"`
	To          string                               `json:"to"`
	Body        string                               `json:"body"`
	At          string                               `json:"at"`
	RequestID   string                               `json:"requestId,omitempty"`
	FromName    string                               `json:"fromName,omitempty"`
	FromHarness string                               `json:"fromHarness,omitempty"`
	FromDuty    string                               `json:"fromDuty,omitempty"`
	Deliveries  []collaborationmodel.MessageDelivery `json:"deliveries,omitempty"`
}

type ConversationAttempt struct {
	Attempt  int   `json:"attempt"`
	Messages int   `json:"messages"`
	LastSeq  int64 `json:"lastSeq"`
}
