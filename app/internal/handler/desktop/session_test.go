package desktop

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestASessionReportsNotReadyUntilItIsSet(t *testing.T) {
	var session Session
	if _, err := session.get(); !errors.Is(err, erp.NotReady) {
		t.Fatalf("new session = %v", err)
	}
	session.Set(context.Background())
	if _, err := session.get(); err != nil {
		t.Fatalf("set session = %v", err)
	}
	session.Clear()
	if _, err := session.get(); !errors.Is(err, erp.NotReady) {
		t.Fatalf("cleared session = %v", err)
	}
}

func TestAFailedSessionReportsTheFailureUntilItIsSetAgain(t *testing.T) {
	var session Session
	session.Fail(erp.IssueExecutionFailed)
	if _, err := session.get(); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("failed session = %v", err)
	}
	session.Set(context.Background())
	if _, err := session.get(); err != nil {
		t.Fatalf("session set after a failure = %v", err)
	}
}
