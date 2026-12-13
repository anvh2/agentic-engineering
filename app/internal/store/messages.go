package store

import collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

type MessageInsert struct {
	Message collaborationapi.Message
	TurnID  *string
	Digest  string
	Key     string
	Binding *MessageBinding
	Review  *collaborationapi.Review
}

type MessageBinding struct {
	IssueUID string
	Attempt  int
}
