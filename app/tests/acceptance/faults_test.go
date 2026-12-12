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

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// E2E-14 Deterministic fault injection. Each case makes the native side fail
// in one way and checks, on the real runtime: the failure is reported with a
// reason the Director can act on, nothing is reported as success, the issue
// never moves to Done, retries stay bounded, the outcome survives a restart and
// no secret reaches storage or evidence.

const leakedKey = "sk-ant-api03-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789abcd"

func TestE2E14NativeFaults(t *testing.T) {
	cases := []struct {
		name  string
		queue func(f *execfixture.Fixture)
		// Substrings, any of which the Director-facing error must contain.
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
			view := f.Wait(t, workflowapi.PhaseFailed)

			if view.Error == "" {
				t.Fatal("a failure must carry a reason")
			}
			matched := false
			for _, want := range tc.wantAny {
				matched = matched || strings.Contains(view.Error, want)
			}
			if !matched {
				t.Fatalf("error %q gives the Director nothing to act on (want one of %v)", view.Error, tc.wantAny)
			}
			if f.IssueStatus(t) == workmodel.Done || view.Phase == workflowapi.PhaseAccepted || len(view.Reviews) != 0 {
				t.Fatalf("a failed turn was reported as progress: status=%s reviews=%d", f.IssueStatus(t), len(view.Reviews))
			}
			if calls := f.AssigneeAdapter().Calls(); calls < 1 || calls > 3 {
				t.Fatalf("native turns = %d, retries must stay within the bound", calls)
			}
			if f.ReviewerAdapter().Calls() != 0 {
				t.Fatal("the Reviewer must not run on a failed implementation")
			}
			f.Restart(t)
			if again := f.View(t); again.Phase != workflowapi.PhaseFailed || again.Error == "" {
				t.Fatalf("failure lost on restart: %+v", again)
			}
			assertNoSecret(t, f.Dir, leakedKey)
		})
	}
}

// An unavailable harness is refused before any native turn runs, and the
// Director can fix it and start again.
func TestE2E14UnavailableHarnessRunsNoTurn(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: healthCriteria})
	f.SetResolver(func(string, string) (string, error) { return "", errors.New("claude binary was not found") })
	view, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID})
	if err == nil && view.Phase != workflowapi.PhaseFailed {
		// Preflight may report asynchronously.
		view = f.Wait(t, workflowapi.PhaseFailed)
	}
	if f.AssigneeAdapter().Calls()+f.ReviewerAdapter().Calls() != 0 {
		t.Fatal("no native turn may run when the harness is unavailable")
	}
	if err == nil && view.Error == "" {
		t.Fatal("the Director must be told why the issue did not start")
	}
	if f.IssueStatus(t) == workmodel.Done {
		t.Fatal("issue moved to Done")
	}
}

// assertNoSecret scans every file under dir, including the SQLite file and its
// write-ahead log, for a secret.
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
