package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
)

// IntegrateRequest asks Antra to look for an issue's reviewed change in its
// target branch. Commit names a commit of the branch; empty is its tip.
type IntegrateRequest struct {
	Commit string `json:"commit,omitempty"`
}

// IntegrateResult is what Antra found in each repository the change touches.
type IntegrateResult struct {
	Issue      string                          `json:"issue"`
	Integrated bool                            `json:"integrated"`
	Checks     []executionapi.IntegrationCheck `json:"checks"`
}

var integrateCommand = command{
	name:    "integrate",
	summary: "Have Antra verify that the issue's reviewed change is in its target branch, which lets dependents start (Lead only)",
	usage:   "antra issue integrate <id|key> [--commit <sha>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		commit := fs.String("commit", "", "commit of the target branch that holds the change (default: the branch's tip)")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			result, err := client.IntegrateIssue(ctx, args[0], IntegrateRequest{Commit: *commit})
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printIntegration(w, result) }, nil
		}
	},
}

// IntegrateIssue verifies the integration of an issue's reviewed change.
func (c *Client) IntegrateIssue(ctx context.Context, ref string, req IntegrateRequest) (IntegrateResult, error) {
	var result IntegrateResult
	err := c.do(ctx, http.MethodPost, issuePath(ref)+"/integrate", nil, req, &result)
	return result, err
}

func (s *Server) integrateIssue(ctx context.Context, c *call) (any, *Error) {
	var req IntegrateRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	issue, _, executions, failed := s.leadControl(ctx, c, "integrate a reviewed change")
	if failed != nil {
		return nil, failed
	}
	checks, err := executions.Integrate(ctx, issue.ID, req.Commit)
	if err != nil {
		return nil, reasonError(err, "execution")
	}
	missing := slices.ContainsFunc(checks, func(check executionapi.IntegrationCheck) bool { return !check.Integrated })
	if !missing {
		s.notify(issue.ID)
	}
	return IntegrateResult{Issue: issue.Key, Integrated: !missing, Checks: checks}, nil
}

func printIntegration(w io.Writer, result IntegrateResult) {
	verdict := "is integrated"
	if !result.Integrated {
		verdict = "is not integrated: the branch does not hold exactly the reviewed change"
	}
	fmt.Fprintf(w, "%s %s\n", result.Issue, verdict)
	for _, check := range result.Checks {
		found := "not found"
		if check.Integrated {
			found = check.Commit
		}
		fmt.Fprintf(w, "  %s %s: %s\n", check.Repository, check.Branch, found)
	}
}
