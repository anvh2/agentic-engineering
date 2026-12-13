package collaboration

import (
	"fmt"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

type SubmitReviewInput struct {
	Verdict      collmodel.Verdict
	Summary      string
	Verification string
}

func ReviewNotice(verdict collmodel.Verdict, summary, verification string) string {
	return fmt.Sprintf("Review verdict: %s\n\nFindings:\n%s\n\nVerification:\n%s", verdict, summary, verification)
}
