package collaboration

type MessageKind string

const (
	MessageMail    MessageKind = "MAIL"
	MessageHandoff MessageKind = "HANDOFF"
	MessageReview  MessageKind = "REVIEW"
)

const ReviewKeyPrefix = "review-"

const HandoffKeyPrefix = "handoff-"

type Verdict string

const (
	VerdictApproved         Verdict = "APPROVED"
	VerdictChangesRequested Verdict = "CHANGES_REQUESTED"
)
