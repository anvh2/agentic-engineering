package collaboration

const (
	MessageDeliveryQueued    = "QUEUED"
	MessageDeliveryDelivered = "DELIVERED"
	MessageDeliveryFailed    = "FAILED"
)

type MessageDelivery struct {
	MessageSeq int64  `json:"-"`
	Recipient  string `json:"recipient"`
	Status     string `json:"status"`
	TurnID     string `json:"-"`
	Error      string `json:"error,omitempty"`
}
