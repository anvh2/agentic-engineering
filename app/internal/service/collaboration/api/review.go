package collaboration

import (
	"fmt"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// SubmitReviewInput is what a reviewer may choose.
type SubmitReviewInput struct {
	Verdict      collmodel.Verdict
	Summary      string
	Verification string // what the reviewer checked and the observed results
}

// ReviewNotice is the message body submit_review sends the assignee.
func ReviewNotice(verdict collmodel.Verdict, summary, verification string) string {
	return fmt.Sprintf("Review verdict: %s\n\nFindings:\n%s\n\nVerification:\n%s", verdict, summary, verification)
}
