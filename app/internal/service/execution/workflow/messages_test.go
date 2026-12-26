package workflow

import (
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestOnlyDirectorAndLeadMessagesAreDeliverable(t *testing.T) {
	lead := models.Message{SenderType: models.SenderTypeAgent, Sender: "alex", Metadata: models.MessageMetadata{Lead: true}}
	cases := []struct {
		name    string
		message models.Message
		want    bool
		label   string
	}{
		{"director", models.Message{SenderType: models.SenderTypeHuman, Sender: models.UsernameHuman}, true, ""},
		{"lead", lead, true, "Message from the Lead (alex), not the Director: "},
		{"agent", models.Message{SenderType: models.SenderTypeAgent, Sender: "dev"}, false, ""},
		{"system", models.Message{SenderType: models.SenderTypeSystem}, false, ""},
	}
	for _, c := range cases {
		if got := deliverable(c.message); got != c.want {
			t.Errorf("%s deliverable = %v", c.name, got)
		}
		if got := leadLabel(c.message); got != c.label {
			t.Errorf("%s label = %q", c.name, got)
		}
	}
	queued := lead
	queued.Metadata.Deliveries = []models.MessageDelivery{{Recipient: "dev", Status: models.MessageDeliveryQueued}}
	if !undelivered(queued, "dev") || undelivered(queued, "rev") {
		t.Fatal("a queued Lead message is pending for its recipient only")
	}
}
