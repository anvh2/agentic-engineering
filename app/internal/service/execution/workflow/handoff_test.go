package workflow

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestValidatedReviewMessagesIgnoresDiscardedVerdict(t *testing.T) {
	valid := models.Message{ID: 1, Verdict: models.ReviewVerdictChangesRequested,
		Metadata: models.MessageMetadata{Review: &models.MessageReview{CheckpointRecord: true}}}
	discarded := models.Message{ID: 2, Verdict: models.ReviewVerdictApproved,
		Metadata: models.MessageMetadata{Review: &models.MessageReview{CheckpointRecord: true}}}
	row := models.Execution{Metadata: models.ExecutionMetadata{LastReviewID: 1}}
	if got := validatedReviewMessages(row, []models.Message{valid, discarded}); len(got) != 1 || got[0].ID != valid.ID {
		t.Fatalf("discarded review became authoritative: %+v", got)
	}
	row.Metadata.LastReviewID = 0
	if got := validatedReviewMessages(row, []models.Message{valid, discarded}); len(got) != 0 {
		t.Fatalf("unvalidated checkpoint record became authoritative: %+v", got)
	}
}
