package models

import (
	"slices"
	"testing"
)

func TestEachStateOfAContextTextHasItsAction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action ContextAction
		item   ContextItem
		want   []ContextState
	}{
		{
			name:   "discovered",
			action: ContextActionSearch,
			item:   ContextItem{Status: "approved", Bytes: 900},
			want:   []ContextState{{"SELECTED", "DISCOVERY", 900, "approved: returned by a search"}},
		},
		{
			name:   "retrieved and refused",
			action: ContextActionRead,
			item:   ContextItem{Status: "draft", Bytes: 900},
			want:   []ContextState{{"RETRIEVED", "ON_DEMAND", 900, "draft: loaded for a read"}},
		},
		{
			name:   "supplied",
			action: ContextActionRead,
			item:   ContextItem{Status: "approved", Bytes: 900, Supplied: 900},
			want: []ContextState{
				{"RETRIEVED", "ON_DEMAND", 900, "approved: loaded for a read"},
				{"INJECTED", "ON_DEMAND", 900, "approved: returned to the turn"},
			},
		},
		{
			name:   "supplied in part",
			action: ContextActionRead,
			item:   ContextItem{Status: "outcome", Bytes: 900, Offset: 300, Supplied: 200},
			want: []ContextState{
				{"RETRIEVED", "ON_DEMAND", 900, "outcome: loaded for a read"},
				{"INJECTED", "ON_DEMAND", 200, "outcome: bytes 300 to 500 of 900 returned to the turn"},
			},
		},
	} {
		if got := tc.item.States(tc.action); !slices.Equal(got, tc.want) {
			t.Errorf("%s = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
