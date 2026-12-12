package runtime

import (
	"sync"
	"time"
)

// credentialRegistry holds the per-turn bearer credentials. A credential
// authenticates one native process, so it never outlives the process that
// issued it: the registry is memory only, and the validity of a credential
// comes from the turn, session and generation state in the store. Only the
// SHA-256 digest of a token is held.
type credentialRegistry struct {
	mu     sync.Mutex
	byHash map[string]credential
	byTurn map[string]string // turn ID -> digest
}

type credential struct {
	turnID  string
	expires time.Time
}

func newCredentialRegistry() credentialRegistry {
	return credentialRegistry{byHash: map[string]credential{}, byTurn: map[string]string{}}
}

func (r *credentialRegistry) issue(turnID, digest string, expires time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byHash[digest] = credential{turnID: turnID, expires: expires}
	r.byTurn[turnID] = digest
}

// lookup returns the credential a digest names.
func (r *credentialRegistry) lookup(digest string) (credential, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.byHash[digest]
	return c, ok
}

// expiration returns when the credential of a turn expires.
func (r *credentialRegistry) expiration(turnID string) (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	digest, ok := r.byTurn[turnID]
	if !ok {
		return time.Time{}, false
	}
	return r.byHash[digest].expires, true
}

// revoke forgets the credential of a turn; revoking twice is harmless.
func (r *credentialRegistry) revoke(turnID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if digest, ok := r.byTurn[turnID]; ok {
		delete(r.byHash, digest)
		delete(r.byTurn, turnID)
	}
}
