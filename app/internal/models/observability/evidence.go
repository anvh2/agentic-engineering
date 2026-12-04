package observability

import "time"

type TurnStatus string

const (
	TurnStatusRunning   TurnStatus = "RUNNING"
	TurnStatusSucceeded TurnStatus = "SUCCEEDED"
	TurnStatusFailed    TurnStatus = "FAILED"
	TurnStatusStopped   TurnStatus = "STOPPED"
)

type AcceptanceVerdict string

const (
	AcceptanceVerdictPassed     AcceptanceVerdict = "PASSED"
	AcceptanceVerdictFailed     AcceptanceVerdict = "FAILED"
	AcceptanceVerdictUnverified AcceptanceVerdict = "UNVERIFIED"
)

type ArtifactKind string

const (
	ArtifactKindCommit      ArtifactKind = "COMMIT"
	ArtifactKindPullRequest ArtifactKind = "PULL_REQUEST"
	ArtifactKindCheck       ArtifactKind = "CHECK"
	ArtifactKindPatch       ArtifactKind = "PATCH"
)

// TraceAgent captures the participant identity at execution time.
type TraceAgent struct {
	UID        string
	AgentUID   string
	Role       string
	Harness    string
	CapturedAt time.Time
}

// AgentTurn references a participant snapshot and operation in the same trace.
type AgentTurn struct {
	UID           string
	TraceAgentUID string
	SpanUID       string
	Ordinal       int
	Phase         string
	Status        TurnStatus
	StartedAt     time.Time
	EndedAt       *time.Time
}

// KnowledgeAccess links a turn to observed context evidence, not document text.
type KnowledgeAccess struct {
	UID                 string
	AgentTurnUID        string
	ContextComponentUID string
	OccurredAt          time.Time
}

// AcceptanceEvidence is an observation, not authoritative approval state.
type AcceptanceEvidence struct {
	UID          string
	SpanUID      string
	CriterionKey string
	Verdict      AcceptanceVerdict
	EvidenceRef  string
	ObservedAt   time.Time
}

// DeliveryArtifact stores a sanitized reference rather than source content.
type DeliveryArtifact struct {
	UID         string
	SpanUID     string
	Kind        ArtifactKind
	ArtifactRef string
	ObservedAt  time.Time
}
