package cli

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const (
	// DefaultGrantTTL bounds a grant issued with a non-positive TTL.
	DefaultGrantTTL = 12 * time.Hour
	tokenBytes      = 32
	maxTokenLength  = 128
)

var errUnauthorized = errors.New("unauthorized")

// Scope is the identity and reach of one agent session. ProjectID 0 is an
// all-projects grant (the Director console or an all-projects agent chat).
type Scope struct {
	AgentID   int64
	AgentName string
	ProjectID int64
	Label     string
	// ConversationID is the direct conversation of a chat session; the
	// documents it writes are shown in that conversation. Zero otherwise.
	ConversationID int64
}

// Credentials let one native agent session reach the CLI server.
type Credentials struct {
	Socket, Token string
}

// Env returns the environment the antra binary reads its credentials from.
func (c Credentials) Env() map[string]string {
	return map[string]string{envSocket: c.Socket, envToken: c.Token}
}

type grant struct {
	digest  [sha256.Size]byte
	scope   Scope
	expires time.Time
}

// Grants is the in-memory broker of CLI bearer tokens. Tokens never leave
// the process except through Credentials; only their SHA-256 digests are kept.
type Grants struct {
	socket string
	now    func() time.Time
	mu     sync.Mutex
	byHash map[[sha256.Size]byte]grant
}

func NewGrants(socket string) *Grants {
	return &Grants{socket: socket, now: time.Now, byHash: make(map[[sha256.Size]byte]grant)}
}

// Issue mints a random 32-byte token for scope. The returned function revokes
// it; calling it more than once is harmless.
func (g *Grants) Issue(scope Scope, ttl time.Duration) (Credentials, func()) {
	if ttl <= 0 {
		ttl = DefaultGrantTTL
	}
	raw := make([]byte, tokenBytes)
	_, _ = rand.Read(raw) // crypto/rand.Read never returns an error.
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	g.mu.Lock()
	g.byHash[digest] = grant{digest: digest, scope: scope, expires: g.now().Add(ttl)}
	g.mu.Unlock()
	var once sync.Once
	return Credentials{Socket: g.socket, Token: token}, func() {
		once.Do(func() {
			g.mu.Lock()
			delete(g.byHash, digest)
			g.mu.Unlock()
		})
	}
}

// Resolve returns the scope of a live token. Unknown, revoked and expired
// tokens are all reported as errUnauthorized.
func (g *Grants) Resolve(token string) (Scope, error) {
	if token == "" || len(token) > maxTokenLength {
		return Scope{}, errUnauthorized
	}
	digest := sha256.Sum256([]byte(token))
	g.mu.Lock()
	defer g.mu.Unlock()
	found, ok := g.byHash[digest]
	if !ok || subtle.ConstantTimeCompare(found.digest[:], digest[:]) != 1 {
		return Scope{}, errUnauthorized
	}
	if !g.now().Before(found.expires) {
		delete(g.byHash, digest)
		return Scope{}, errUnauthorized
	}
	return found.scope, nil
}

// RevokeAll ends every grant, for example when the application shuts down.
func (g *Grants) RevokeAll() {
	g.mu.Lock()
	clear(g.byHash)
	g.mu.Unlock()
}
