package agent

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

type stalledSessionInput struct {
	*io.PipeWriter
	started chan struct{}
	once    sync.Once
}

func (s *stalledSessionInput) Write(data []byte) (int, error) {
	s.once.Do(func() { close(s.started) })
	return s.PipeWriter.Write(data)
}

func TestPersistentTurnCancellationDuringInput(t *testing.T) {
	for _, kind := range []Kind{Claude, Codex} {
		t.Run(string(kind), func(t *testing.T) {
			r, w := io.Pipe()
			defer r.Close()
			input := &stalledSessionInput{PipeWriter: w, started: make(chan struct{})}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() {
				var err error
				switch kind {
				case Claude:
					s := &claudeSession{stdin: input, done: make(chan struct{})}
					_, err = s.turn(ctx, "check", true, nil)
				case Codex:
					s := &codexSession{stdin: input, done: make(chan struct{}), pending: map[int64]chan codexRPC{}}
					_, err = s.turn(ctx, TurnSpec{Prompt: "check"}, nil)
				}
				result <- err
			}()
			select {
			case <-input.started:
			case <-time.After(time.Second):
				t.Fatal("turn did not reach the input write")
			}
			cancel()
			select {
			case err := <-result:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancelled input: %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("cancelled turn still waiting for the harness to read its input")
			}
		})
	}
}
