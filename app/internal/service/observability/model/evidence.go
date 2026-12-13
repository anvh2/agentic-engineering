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

type TraceAgent struct {
	UID        string
	AgentUID   string
	Role       string
	Harness    string
	CapturedAt time.Time
}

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

type KnowledgeAccess struct {
	UID                 string
	AgentTurnUID        string
	ContextComponentUID string
	OccurredAt          time.Time
}

type AcceptanceEvidence struct {
	UID          string
	SpanUID      string
	CriterionKey string
	Verdict      AcceptanceVerdict
	EvidenceRef  string
	ObservedAt   time.Time
}

type DeliveryArtifact struct {
	UID         string
	SpanUID     string
	Kind        ArtifactKind
	ArtifactRef string
	ObservedAt  time.Time
}
