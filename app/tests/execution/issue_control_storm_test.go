package execution_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/google/uuid"
)

// TestConcurrentControlsLaunchOneTurn fires Retry, Start fresh, Stop and a
// Director comment at a stopped execution at the same moment. One control may
// launch the next turn; no other may start a second native turn, hang, or leave
// the execution unable to stop and run again.
func TestConcurrentControlsLaunchOneTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	started := make(chan agent.TurnSpec, 16)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/partial.txt": "x\n"}, started))
	f.Start(t)
	<-started
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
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
			_, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID})
			return err
		})
		control(func() error {
			_, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID, Fresh: true})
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
	// The winner prepares a worktree before its turn runs: wait for that turn,
	// then give a wrongly admitted second turn the time to show itself.
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("no control launched a turn")
	}
	time.Sleep(500 * time.Millisecond)

	if got := len(f.AssigneeAdapter().Specs()) - launched; got != 1 {
		t.Fatalf("native turns launched by the storm = %d, want 1", got)
	}
	if _, err := f.Service.Stop(f.IssueID); err != nil {
		t.Fatalf("stop after the storm: %v", err)
	}
	f.Wait(t, workflowapi.PhaseStopped)
}
