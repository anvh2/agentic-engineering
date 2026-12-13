package delivery

type stepResult struct {
	moved bool
	again bool
}

type commitResult struct {
	Commit string `json:"commit"`
}
