package collaboration

// Delivery states of a Director message to one participant.
const (
	MessageDeliveryQueued    = "QUEUED"
	MessageDeliveryDelivered = "DELIVERED"
	MessageDeliveryFailed    = "FAILED"
)

// MessageDelivery is the state of one Director message for one recipient.
type MessageDelivery struct {
	MessageSeq int64 `json:"-"`
	// Recipient is the participant's username in the message's objective.
	Recipient string `json:"recipient"`
	Status    string `json:"status"`
	// TurnID is the native turn that carried the message; empty until one did.
	TurnID string `json:"-"`
	// Error says why the carrying turn failed; empty unless Status is failed.
	Error string `json:"error,omitempty"`
}
