package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func TestExitCodesFollowTheErrorCode(t *testing.T) {
	want := map[string]int{
		"": ExitOK, CodeUsage: ExitUsage, CodeInvalid: ExitUsage, CodeNotRunning: ExitUnavailable, CodeNotReady: ExitUnavailable,
		CodeUnauthorized: ExitUnauthorized, CodeForbidden: ExitUnauthorized, CodeNotFound: ExitNotFound, CodeConflict: ExitConflict,
		CodeTimeout: ExitFailure, CodeCanceled: ExitFailure, CodeInternal: ExitFailure, "surprise": ExitFailure,
	}
	for code, exit := range want {
		if got := ExitCode(code); got != exit {
			t.Errorf("ExitCode(%q) = %d, want %d", code, got, exit)
		}
	}
}

func TestServiceErrorsKeepOnlyPublicMessages(t *testing.T) {
	cases := []struct {
		err  error
		code string
	}{
		{erp.NotReady, CodeNotReady},
		{erp.NotFound, CodeNotFound},
		{erp.IssueNotFound, CodeNotFound},
		{erp.Conflict, CodeConflict},
		{erp.Conflictf("busy"), CodeConflict},
		{erp.Invalid(erp.IssueTitleRequired), CodeInvalid},
		{erp.IssueAssignmentRequired, CodeInvalid},
		{erp.Forbidden, CodeForbidden},
		{erp.Unauthenticated, CodeUnauthorized},
		{errors.New("disk path /secret failed"), CodeInternal},
		{context.Canceled, CodeInternal},
		{failure(CodeConflict, "kept"), CodeConflict},
	}
	for _, c := range cases {
		got := serviceError(c.err)
		if got.Code != c.code {
			t.Errorf("serviceError(%v) = %+v, want %s", c.err, got, c.code)
		}
	}
	if got := serviceError(errors.New("disk path /secret failed")); got.Message != erp.Internal.Error() {
		t.Fatalf("an internal error leaked %q", got.Message)
	}
	if got := serviceError(erp.Invalid(erp.IssueTitleRequired)); got.Message != erp.IssueTitleRequired.Error() {
		t.Fatalf("validation message = %q", got.Message)
	}
}
