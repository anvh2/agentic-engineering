package agent

import (
	"encoding/json"
	"errors"
	"testing"
)

// repliesThenExits answers each request and ends the process before the caller
// can look at either.
type repliesThenExits struct {
	session *codexSession
	reply   bool
}

func (r *repliesThenExits) Write(data []byte) (int, error) {
	var request struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(data, &request); err != nil {
		return 0, err
	}
	if r.reply {
		r.session.mu.Lock()
		r.session.pending[request.ID] <- codexRPC{Result: json.RawMessage(`{"turn":{"id":"turn-1"}}`)}
		r.session.mu.Unlock()
	}
	close(r.session.done)
	return len(data), nil
}

func (*repliesThenExits) Close() error { return nil }

// #148: a reply that was read before the process ended is the answer.
func TestCodexReplyReadBeforeTheExitIsKept(t *testing.T) {
	call := func(reply bool) (string, error) {
		s := &codexSession{done: make(chan struct{}), pending: map[int64]chan codexRPC{}}
		s.stdin = &repliesThenExits{session: s, reply: reply}
		var response struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		err := s.call(t.Context(), "turn/start", nil, &response)
		return response.Turn.ID, err
	}
	for range 100 { // a select between two ready channels is random
		if id, err := call(true); err != nil || id != "turn-1" {
			t.Fatalf("reply lost: %q %v", id, err)
		}
	}
	if _, err := call(false); !errors.Is(err, ErrSessionLost) {
		t.Fatalf("an exit without a reply is a lost session: %v", err)
	}
}
