package delivery

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// A held issue is neither recovered nor retried, and its records stay as they were.
func TestAHeldIssueIsNotDelivered(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.PullRequests, true)
	b.git.setFail("push", "api", errors.New("the network dropped"))
	b.drive()
	b.git.setFail("push", "api", nil)
	b.restart()
	b.service.Hold(issueUID)
	before, events := b.group(), len(b.events())
	r := b.repo("api")

	for action, run := range map[string]func() error{
		"drive": func() error { return b.service.Drive(b.ctx, before.UID) },
		"retry": func() error { return b.service.Retry(b.ctx, issueUID, r.Path, strconv.Itoa(r.Recovery.Revision)) },
	} {
		if err := run(); !errors.Is(err, erp.IssueRecordUnreadable) {
			t.Errorf("%s = %v", action, err)
		}
	}
	if after := b.group(); !reflect.DeepEqual(after, before) || len(b.events()) != events || b.provider.creates != 0 {
		t.Fatalf("a held delivery changed: %+v", after)
	}
	if got := b.repo("api"); got.Status != delivery.Failed {
		t.Fatalf("repository = %s", got.Status)
	}
}
