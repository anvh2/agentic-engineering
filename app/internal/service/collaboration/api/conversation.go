package collaboration

type ConversationPage struct {
	IssueID  string                `json:"issueId"`
	Attempt  int                   `json:"attempt"`
	Attempts []ConversationAttempt `json:"attempts"`
	Messages []ConversationMessage `json:"messages"`
	HasMore  bool                  `json:"hasMore"`
}
