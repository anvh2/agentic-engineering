package acceptance_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const leakedKey = "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abcd"

func TestE2E14NativeFaults(t *testing.T) {
	cases := []struct {
		name    string
		queue   func(f *execfixture.Fixture)
		wantAny []string
	}{
		{"login failure", func(f *execfixture.Fixture) {
			f.AssigneeAdapter().QueueNativeError("Not logged in · Please run /login")
		}, []string{"login", "Login", "sign in", "native"}},
		{"quota exhaustion", func(f *execfixture.Fixture) {
			f.AssigneeAdapter().QueueNativeError("Claude usage limit reached. Your limit will reset at 5pm.")
		}, []string{"limit", "quota", "native"}},
		{"native timeout", func(f *execfixture.Fixture) {
			f.AssigneeAdapter().QueueError(fmt.Errorf("native turn timed out: %w", context.DeadlineExceeded))
		}, []string{"timed out", "deadline", "failed"}},
		{"crash with a credential in the output", func(f *execfixture.Fixture) {
			f.AssigneeAdapter().Queue(agentmock.Response{
				Events: []agent.Event{{
					Seq:  1,
					Type: "assistant",
					Raw:  []byte(`{"type":"assistant","message":{"content":[{"type":"text","text":"key ` + leakedKey + `"}]}}`),
				}},
				Result: agent.TurnResult{NativeError: "request failed using " + leakedKey, NativeSessionID: "mock-session"},
			})
		}, []string{"native", "failed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{Description: healthCriteria, MCP: true})
			tc.queue(f)
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseFailed)

			if view.Metadata.Error == "" {
				t.Fatal("a failure must carry a reason")
			}
			matched := false
			for _, want := range tc.wantAny {
				matched = matched || strings.Contains(view.Metadata.Error, want)
			}
			if !matched {
				t.Fatalf("error %q gives the Director nothing to act on (want one of %v)", view.Metadata.Error, tc.wantAny)
			}
			if reviews := f.Reviews(t, f.IssueID); f.IssueStatus(t) == models.IssueStatusDone || view.Phase == models.ExecutionPhaseAccepted || len(reviews) != 0 {
				t.Fatalf("a failed turn was reported as progress: status=%s reviews=%d", f.IssueStatus(t), len(reviews))
			}
			if calls := f.AssigneeAdapter().Calls(); calls < 1 || calls > 3 {
				t.Fatalf("native turns = %d, retries must stay within the bound", calls)
			}
			if f.ReviewerAdapter().Calls() != 0 {
				t.Fatal("the Reviewer must not run on a failed implementation")
			}
			f.Restart(t)
			if again := f.View(t); again.Phase != models.ExecutionPhaseFailed || again.Metadata.Error == "" {
				t.Fatalf("failure lost on restart: %+v", again)
			}
			assertNoSecret(t, f.Dir, leakedKey)
		})
	}
}

func TestE2E14UnavailableHarnessRunsNoTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: healthCriteria})
	f.SetResolver(func(models.Harness, string) (string, error) { return "", errors.New("claude binary was not found") })
	view, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID})
	if err == nil && view.Phase != models.ExecutionPhaseFailed {
		view = f.Wait(t, models.ExecutionPhaseFailed)
	}
	if f.AssigneeAdapter().Calls()+f.ReviewerAdapter().Calls() != 0 {
		t.Fatal("no native turn may run when the harness is unavailable")
	}
	if err == nil && view.Metadata.Error == "" {
		t.Fatal("the Director must be told why the issue did not start")
	}
	if f.IssueStatus(t) == models.IssueStatusDone {
		t.Fatal("issue moved to Done")
	}
}

func assertNoSecret(t *testing.T, dir, secret string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if strings.Contains(path, "/.git/") || strings.Contains(path, "/.worktrees/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), secret) {
			return fmt.Errorf("secret found in %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
