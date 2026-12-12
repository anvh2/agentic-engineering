package collaboration

// HandoffInput is one finished assignee turn. The runtime builds the text from
// the turn's final response; the agent makes no call for it.
type HandoffInput struct {
	ObjectiveID string
	TurnID      string
	Reviewer    string // participant handle
	Body        string // the message to the reviewer
}
