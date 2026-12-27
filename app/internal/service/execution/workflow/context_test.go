package workflow

import (
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestARequiredEntryIsCoveredByItsTextOrAPartOfIt(t *testing.T) {
	section := models.ContextEntry{Ref: "AEP-DOC-1@r2", Section: 4}
	whole := models.ContextEntry{Ref: "AEP-DOC-1@r2"}
	for _, tc := range []struct {
		entry    models.ContextEntry
		supplied string
		want     bool
	}{
		{section, "AEP-DOC-1@r2#4", true},
		{section, "AEP-DOC-1@r2", true},
		{section, "AEP-DOC-1@r2#5", false},
		{section, "AEP-DOC-1@r3#4", false},
		{whole, "AEP-DOC-1@r2#5", true},
		{whole, "AEP-DOC-12@r2", false},
	} {
		if got := covered(tc.entry, []string{tc.supplied}); got != tc.want {
			t.Errorf("%s covers %s = %v", tc.supplied, entryRef(tc.entry), got)
		}
	}
}

func TestAnExplanationIsTakenFromItsOwnLine(t *testing.T) {
	entry := models.ContextEntry{Ref: "AEP-DOC-1@r2", Section: 4}
	for text, want := range map[string]string{
		"Done.\nCONTEXT: AEP-DOC-1@r2#4: already known":                  "already known",
		"- CONTEXT: `AEP-DOC-1@r2#4`: already known":                     "already known",
		"CONTEXT: AEP-DOC-1@r2: not needed":                              "not needed",
		"CONTEXT: AEP-DOC-1@r2: general\nCONTEXT: AEP-DOC-1@r2#4: exact": "exact",
		"CONTEXT: AEP-DOC-2@r2#4: another":                               noExplanation,
		"CONTEXT: AEP-DOC-1@r2#4":                                        noExplanation,
		"The CONTEXT: AEP-DOC-1@r2#4: in a sentence":                     noExplanation,
		"": noExplanation,
	} {
		if got := explanation(entry, text); got != want {
			t.Errorf("explanation(%q) = %q, want %q", text, got, want)
		}
	}
	if long := explanation(entry, "CONTEXT: AEP-DOC-1@r2#4: "+strings.Repeat("x", 5000)); len(long) > maxExplanation+len("…") {
		t.Errorf("an explanation of %d bytes", len(long))
	}
}

func TestEarlierTextsAreBoundedAndListedEntriesComeFirst(t *testing.T) {
	manifest := &models.ContextManifest{Entries: []models.ContextEntry{{
		Kind:     models.ContextKindDocument,
		Ref:      "AEP-DOC-1@r1",
		Status:   "approved",
		Reason:   "why",
		Required: true,
	}}}
	turn := executionapi.Turn{}
	turn.Participant.Duty = models.DutyAssignee
	call := models.ContextCall{Action: models.ContextActionRead}
	for i := range 50 {
		call.Items = append(call.Items, models.ContextItem{Ref: "AEP-DOC-9@r1#" + strings.Repeat("1", i+1), Supplied: 1})
	}
	turn.Metadata.Context = &models.TurnContext{Calls: []models.ContextCall{call}}
	text := listedContext(manifest, []executionapi.Turn{turn}, models.DutyAssignee)
	if n := strings.Count(text, "\n- AEP-DOC-9@r1#"); n != maxEarlierContext-1 {
		t.Fatalf("%d earlier texts beside one entry", n)
	}
	if other := listedContext(manifest, []executionapi.Turn{turn}, models.DutyReviewer); strings.Contains(other, "AEP-DOC-9") {
		t.Fatalf("the reviewer was told what the assignee was supplied: %s", other)
	}
}
