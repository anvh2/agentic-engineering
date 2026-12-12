package delivery

// stepResult says what one step of a repository's state machine did.
type stepResult struct {
	// moved is true when the repository changed status or evidence.
	moved bool
	// again asks for the next step right away.
	again bool
}

type commitResult struct {
	Commit string `json:"commit"`
}
