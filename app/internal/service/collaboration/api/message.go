package collaboration

import (
	collaborationmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// MessagePage is a bounded, ordered read. Reading advances the caller's read
// cursor: it records "fetched", never "acted upon".
type MessagePage struct {
	Messages  []collaborationmodel.Message `json:"messages"`
	NextAfter int64                        `json:"next_after"`
	HasMore   bool                         `json:"has_more"`
}

// SendMessageInput is what an agent may choose. Author, scope and time are
// assigned by collaboration.
type SendMessageInput struct {
	To             string // participant handle in the same objective, or "" for all
	Body           string
	IdempotencyKey string // required; same key + same content returns the original message, different content is ErrConflict
}

// AfterUnread as the after argument of ReadMessages reads from the caller's
// own read cursor, returning only messages not fetched before.
const AfterUnread int64 = -1
