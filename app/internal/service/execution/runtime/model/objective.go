package runtime

// ObjectiveView is the scoped objective an agent may read.
type ObjectiveView struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Status       string        `json:"status"`
	You          Participant   `json:"you"`
	Participants []Participant `json:"participants"`
}
