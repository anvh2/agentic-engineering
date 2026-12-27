package runtime

import (
	"sync"
	"time"

	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
)

type credentialRegistry struct {
	mu     sync.Mutex
	byHash map[string]credential
	byTurn map[int64]string
	// contexts holds what each running turn took in from Project Memory.
	contexts map[int64]memoryapi.Access
}

type credential struct {
	turnID  int64
	expires time.Time
}

func newCredentialRegistry() *credentialRegistry {
	return &credentialRegistry{byHash: map[string]credential{}, byTurn: map[int64]string{}, contexts: map[int64]memoryapi.Access{}}
}

func (r *credentialRegistry) issue(turnID int64, digest string, expires time.Time) {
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

func (r *credentialRegistry) revoke(turnID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if digest, ok := r.byTurn[turnID]; ok {
		delete(r.byHash, digest)
		delete(r.byTurn, turnID)
	}
	delete(r.contexts, turnID)
}

func (r *credentialRegistry) context(turnID int64) memoryapi.Access {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.contexts[turnID]
}

// openContext keeps turn as the context of a turn that still has its
// credential, unless another call was first. It returns the one that is kept.
func (r *credentialRegistry) openContext(turnID int64, turn memoryapi.Access) memoryapi.Access {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, live := r.byTurn[turnID]; !live {
		return nil
	}
	if r.contexts[turnID] == nil {
		r.contexts[turnID] = turn
	}
	return r.contexts[turnID]
}
