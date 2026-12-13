package workflow

import (
	"context"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

func TestCloneLockedDoesNotShareMutableViewData(t *testing.T) {
	inputTokens := int64(10)
	exitCode := 0
	service := &Service{}
	execution := &execution{
		view: workflowapi.Execution{
			Repositories: []workflowapi.RepositoryState{{Files: []workspace.File{{Path: "main.go"}}}},
			Runs:         []workflowapi.Run{{Usage: []workflowapi.Usage{{InputTokens: &inputTokens}}}},
			Commands:     []workflowapi.Command{{ExitCode: &exitCode}},
			Activity:     []workflowapi.Activity{{Text: "started"}},
			Messages:     []collaborationapi.ConversationMessage{{Body: "hello"}},
		},
	}

	view := service.cloneLocked(execution)
	view.Repositories[0].Files[0].Path = "changed.go"
	*view.Runs[0].Usage[0].InputTokens = 99
	*view.Commands[0].ExitCode = 1
	view.Activity[0].Text = "changed"
	view.Messages[0].Body = "changed"

	if execution.view.Repositories[0].Files[0].Path != "main.go" || inputTokens != 10 || exitCode != 0 {
		t.Fatal("clone shares nested repository, usage, or command state with the execution")
	}
	if execution.view.Activity[0].Text != "started" || execution.view.Messages[0].Body != "hello" {
		t.Fatal("clone shares view slices with the execution")
	}
}

func TestCloseWaitsForTrackedWorkersWithoutLeakingWaiter(t *testing.T) {
	root, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	service := &Service{ctx: root, cancel: cancelRoot, workers: 1, done: make(chan struct{})}
	releaseWorker := make(chan struct{})
	workerDone := make(chan struct{})
	go func() {
		<-root.Done()
		<-releaseWorker
		service.finishWorker()
		close(workerDone)
	}()

	closeContext, cancelClose := context.WithCancel(context.Background())
	cancelClose()
	if err := service.Close(closeContext); err == nil {
		t.Fatal("Close should respect its already-cancelled context while a worker is active")
	}
	close(releaseWorker)
	<-workerDone
	select {
	case <-service.done:
	default:
		t.Fatal("shutdown completion was not published after the worker exited")
	}
}
