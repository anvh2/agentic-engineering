package chat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// The stored conversation records each permission and Decision card and what
// the Owner chose, without the values typed into a form.
func TestTranscriptRecordsWhatTheOwnerApprovedOrAnswered(t *testing.T) {
	event := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	var stream transcript
	stream.add("text", "Running the tests.")
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p1", Title: "Bash: go test ./...", ToolKind: "execute"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p1", Outcome: acpclient.ApprovalSelected, OptionKind: "allow_once"}))
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p2", Title: "Edit README.md"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p2", Outcome: acpclient.ApprovalSelected, OptionKind: "reject_once"}))
	stream.add("decision", event(acpclient.DecisionRequest{ID: "d1", Title: "Release target", Message: "Pick one",
		Fields: []acpclient.DecisionField{{Key: "token", Title: "API token"}}}))
	stream.add("decision-resolved", event(acpclient.DecisionResolution{ID: "d1", Outcome: acpclient.ApprovalSelected, Action: acpclient.DecisionAccept}))
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p3", Title: "Write go.mod"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p3", Outcome: acpclient.ApprovalStopped}))
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p4", Title: "Delete build/"}))

	want := []struct {
		id     string
		label  string
		status models.MessageBlockStatus
		output string
	}{
		{"permission:p1", "Permission: Bash: go test ./... (execute)", models.MessageBlockStatusCompleted, "allowed it once"},
		{"permission:p2", "Permission: Edit README.md", models.MessageBlockStatusFailed, "declined it"},
		{"decision:d1", "Decision: Release target", models.MessageBlockStatusCompleted, "answered the form"},
		{"permission:p3", "Permission: Write go.mod", models.MessageBlockStatusFailed, "stopped before an answer"},
		{"permission:p4", "Permission: Delete build/", models.MessageBlockStatusPending, "No answer was recorded"},
	}
	var approvals []models.MessageBlock
	for _, block := range stream.blocks {
		if block.Kind == models.MessageBlockKindApproval {
			approvals = append(approvals, block)
		}
	}
	if len(approvals) != len(want) {
		t.Fatalf("approval blocks = %+v", approvals)
	}
	for i, w := range want {
		got := approvals[i]
		if got.ID != w.id || got.Label != w.label || got.Status != w.status || !strings.Contains(got.Output, w.output) {
			t.Errorf("block %d = %+v, want %+v", i, got, w)
		}
	}
	stored, _ := json.Marshal(stream.blocks)
	if strings.Contains(string(stored), "API token") || strings.Contains(string(stored), "token") {
		t.Fatalf("a Decision field was stored: %s", stored)
	}
}
