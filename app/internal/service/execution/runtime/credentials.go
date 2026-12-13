package runtime

import (
	"sync"
	"time"
)

type credentialRegistry struct {
	mu     sync.Mutex
	byHash map[string]credential
	byTurn map[string]string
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

func (r *credentialRegistry) lookup(digest string) (credential, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.byHash[digest]
	return c, ok
}

func (r *credentialRegistry) expiration(turnID string) (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	digest, ok := r.byTurn[turnID]
	if !ok {
		return time.Time{}, false
	}
	return r.byHash[digest].expires, true
}

func (r *credentialRegistry) revoke(turnID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if digest, ok := r.byTurn[turnID]; ok {
		delete(r.byHash, digest)
		delete(r.byTurn, turnID)
	}
}
