package workflow

import (
	"testing"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestEachStateOfAContextTextHasItsAction(t *testing.T) {
	type want struct {
		action observability.ContextAction
		policy string
		bytes  int64
		reason string
	}
	for _, tc := range []struct {
		name   string
		action models.ContextAction
		item   models.ContextItem
		want   []want
	}{
		{
			name:   "discovered",
			action: models.ContextActionSearch,
			item:   models.ContextItem{Status: "approved", Bytes: 900},
			want:   []want{{observability.ContextActionSelected, "DISCOVERY", 900, "approved: returned by a search"}},
		},
		{
			name:   "retrieved and refused",
			action: models.ContextActionRead,
			item:   models.ContextItem{Status: "draft", Bytes: 900},
			want:   []want{{observability.ContextActionRetrieved, "ON_DEMAND", 900, "draft: loaded for a read"}},
		},
		{
			name:   "supplied",
			action: models.ContextActionRead,
			item:   models.ContextItem{Status: "approved", Bytes: 900, Supplied: 900},
			want: []want{
				{observability.ContextActionRetrieved, "ON_DEMAND", 900, "approved: loaded for a read"},
				{observability.ContextActionInjected, "ON_DEMAND", 900, "approved: returned to the turn"},
			},
		},
		{
			name:   "supplied in part",
			action: models.ContextActionRead,
			item:   models.ContextItem{Status: "outcome", Bytes: 900, Offset: 300, Supplied: 200},
			want: []want{
				{observability.ContextActionRetrieved, "ON_DEMAND", 900, "outcome: loaded for a read"},
				{observability.ContextActionInjected, "ON_DEMAND", 200, "outcome: bytes 300 to 500 of 900 returned to the turn"},
			},
		},
	} {
		tc.item.Ref = "AEP-DOC-1@r1#2"
		got := contextComponents(tc.action, tc.item)
		if len(got) != len(tc.want) {
			t.Errorf("%s = %+v", tc.name, got)
			continue
		}
		for i, component := range got {
			state := want{component.Action, component.LoadPolicy, *component.ContentBytes, component.SelectionReason}
			if state != tc.want[i] || component.Kind != "MEMORY" || component.ComponentKey != tc.item.Ref {
				t.Errorf("%s = %+v %+v, want %+v", tc.name, component, state, tc.want[i])
			}
		}
	}
}
