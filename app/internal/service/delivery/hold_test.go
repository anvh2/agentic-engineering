package deliveries

import (
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// A held issue is neither recovered, polled, merged nor retried, even when the
// provider is ready, and its records stay as they were.
func TestAHeldIssueIsNotDelivered(t *testing.T) {
	b := newBed(t, "api")
	b.open()
	b.ready("api")
	b.restart()
	b.service.Hold(issueUID)
	before, events := b.group(), len(b.events())
	r := b.repo("api")
	pr := b.provider.pull(r.DeliveryBranch)
	pr.State, pr.MergeCommit = remote.Merged, "merged-elsewhere"
	b.clock.Advance(2 * time.Minute)

	for action, run := range map[string]func() error{
		"drive":   func() error { return b.service.Drive(b.ctx, before.UID) },
		"refresh": func() error { return b.service.Refresh(b.ctx, issueUID) },
		"merge":   func() error { return b.service.Merge(b.ctx, issueUID, r.Path, r.DeliveryCommit) },
		"retry":   func() error { return b.service.Retry(b.ctx, issueUID, r.Path, strconv.Itoa(r.Recovery.Revision)) },
	} {
		if err := run(); !errors.Is(err, erp.IssueRecordUnreadable) {
			t.Errorf("%s = %v", action, err)
		}
	}
	if after := b.group(); !reflect.DeepEqual(after, before) || len(b.events()) != events || len(b.provider.merges) != 0 {
		t.Fatalf("a held delivery changed: %+v", after)
	}
	if got := b.repo("api"); got.Status != delivery.ReadyToMerge {
		t.Fatalf("repository = %s", got.Status)
	}
}
