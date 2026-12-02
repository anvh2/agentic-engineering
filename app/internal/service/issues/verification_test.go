package issues

import (
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"testing"
)

func TestFollowUpReusesOnlyImmediateReviewEvidence(t *testing.T) {
	view := Execution{Runs: []Run{{TurnID: "review", Duty: core.DutyReviewer, Purpose: purposeReview}, {TurnID: "follow", Duty: core.DutyReviewer, Purpose: purposeVerify, VerificationParent: "review"}}, Commands: []Command{{TurnID: "review", Command: "go test ./...", Succeeded: true}}}
	if !reviewCommandPassedForRun(view, "follow", "go test ./...") {
		t.Fatal("lost same-snapshot independent evidence")
	}
	view.Runs[0].Purpose = purposeRevise
	if reviewCommandPassedForRun(view, "follow", "go test ./...") {
		t.Fatal("trusted evidence across a revision")
	}
}
