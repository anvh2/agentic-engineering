package workflow

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestPublicErrorExposesOnlyCatalogMessages(t *testing.T) {
	private := errors.New("/Users/someone/secret: permission denied")
	cases := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "specific code with a private cause",
			err:  fmt.Errorf("%w: %w", erp.IssueWorkspaceDirty, private),
			want: erp.IssueWorkspaceDirty,
		},
		{
			name: "nested code",
			err:  fmt.Errorf("agent run: %w", fmt.Errorf("%w: detail", erp.IssueNativeRunFailed)),
			want: erp.IssueNativeRunFailed,
		},
		{name: "cancellation", err: fmt.Errorf("stop: %w", context.Canceled), want: context.Canceled},
		{name: "unclassified", err: private, want: erp.IssueExecutionFailed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PublicError(tc.err); got != tc.want {
				t.Fatalf("public error = %v, want %v", got, tc.want)
			}
		})
	}
	if PublicError(nil) != nil {
		t.Fatal("no error stays nil")
	}
}
