package memory

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const chatTokenBytes = 32

// Chats holds the credentials of the native chat sessions that may read
// Project Memory and the context of each running chat turn. Only the digest
// of a credential is kept. A credential has no expiry of its own: it ends
// with its session's process, and reads nothing while no turn runs, which the
// chat time limit bounds.
type Chats struct {
	turns api.Turns

	mu      sync.Mutex
	byToken map[[sha256.Size]byte]int64
	running map[int64]api.Access
}

func NewChats(turns api.Turns) *Chats {
	return &Chats{turns: turns, byToken: map[[sha256.Size]byte]int64{}, running: map[int64]api.Access{}}
}

func (c *Chats) Open(conversationID int64) (string, func()) {
	raw := make([]byte, chatTokenBytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never returns an error.
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byToken[digest] = conversationID
	return token, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.byToken, digest)
	}
}

func (c *Chats) Begin(conversationID, projectID int64) func() *models.TurnContext {
	turn := c.turns.Chat(projectID, conversationID)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.running[conversationID] = turn
	return func() *models.TurnContext {
		c.mu.Lock()
		delete(c.running, conversationID)
		c.mu.Unlock()
		return turn.Record()
	}
}

// Conversation is the conversation a live credential belongs to.
func (c *Chats) Conversation(token string) (int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, ok := c.byToken[sha256.Sum256([]byte(token))]
	return id, ok
}

// Turn is the context of the turn that runs in a conversation, or nil.
func (c *Chats) Turn(conversationID int64) api.Access {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running[conversationID]
}
