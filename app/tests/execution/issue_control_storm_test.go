package execution_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

func TestConcurrentControlsLaunchOneTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 16)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/partial.txt": "x\n"}, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
	launched := len(f.AssigneeAdapter().Specs())
	for range 8 {
		f.AssigneeAdapter().Queue(f.Hang(nil, started))
	}

	var (
		wait    sync.WaitGroup
		release = make(chan struct{})
	)
	control := func(do func() error) {
		wait.Add(1)
		go func() {
			defer wait.Done()
			<-release
			err := do()
			if err != nil && !errors.Is(err, erp.IssueRunning) && !errors.Is(err, erp.Conflict) &&
				!errors.Is(err, erp.IssueWorkspaceBusy) && !errors.Is(err, erp.IssueNotInReview) {
				t.Errorf("unexpected control error: %v", err)
			}
		}()
	}
	for range 3 {
		control(func() error {
			_, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID})
			return err
		})
		control(func() error {
			_, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true})
			return err
		})
	}
	control(func() error {
		_, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "please continue")
		return err
	})
	close(release)
	done := make(chan struct{})
	go func() { wait.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("a control deadlocked")
	}
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("no control launched a turn")
	}
	time.Sleep(500 * time.Millisecond)

	if got := len(f.AssigneeAdapter().Specs()) - launched; got != 1 {
		t.Fatalf("native turns launched by the storm = %d, want 1", got)
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatalf("stop after the storm: %v", err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
}
