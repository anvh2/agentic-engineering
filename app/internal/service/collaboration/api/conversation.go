package collaboration

import (
	collaborationmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

// ConversationPage is one bounded page of an issue conversation. It carries
// the per-attempt counts so a client can offer attempt filters without reading
// the transcript.
type ConversationPage struct {
	IssueID string `json:"issueId"`
	// Attempt is the attempt the page is limited to; zero means every attempt.
	Attempt  int                                      `json:"attempt"`
	Attempts []collaborationmodel.ConversationAttempt `json:"attempts"`
	// Messages are oldest first.
	Messages []collaborationmodel.ConversationMessage `json:"messages"`
	// HasMore reports that older messages match; pass the first message's
	// sequence as beforeSeq to read them.
	HasMore bool `json:"hasMore"`
}
