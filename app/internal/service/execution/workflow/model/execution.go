// Package workflow holds the persisted records of an issue execution: its
// checkpoint and the streamed events of its native turns.
package workflow

// ExecutionCheckpoint is the current workflow state and bounded recovery data.
// Native turn, message, review and usage history have their own records.
type ExecutionCheckpoint struct {
	UID         string
	IssueUID    string
	ObjectiveID string
	Phase       string
	Attempt     int
	// RequestID is the client action that began the attempt; empty when the
	// caller supplied none. It is unique across attempts.
	RequestID string
	Version   int64
	Data      []byte
	// ContextSnapshots is written only when it is not nil; a nil value keeps
	// the stored one. It changes far less often than Data.
	ContextSnapshots []byte
}

// ExecutionEvent is one streamed event of a native turn, in turn order.
type ExecutionEvent struct {
	TurnID   string
	Sequence int
	Kind     string
	Payload  string
	At       string
}
