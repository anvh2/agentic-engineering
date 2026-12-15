package models

type Harness string

const (
	HarnessClaude Harness = "CLAUDE"
	HarnessCodex  Harness = "CODEX"
)

type Actor string

const (
	ActorHuman   Actor = "HUMAN"
	ActorRuntime Actor = "RUNTIME"
)

type WorkspacePolicy string

const (
	WorkspacePolicyIsolated WorkspacePolicy = "ISOLATED"
	WorkspacePolicyCurrent  WorkspacePolicy = "CURRENT"
)

type CommitPolicy string

const (
	CommitPolicyNoCommits    CommitPolicy = "NO_COMMITS"
	CommitPolicyAllowCommits CommitPolicy = "ALLOW_COMMITS"
)

type DeliveryPolicy string

const (
	DeliveryPolicyKeepIsolated  DeliveryPolicy = "KEEP_ISOLATED"
	DeliveryPolicyExportPatches DeliveryPolicy = "EXPORT_PATCHES"
	DeliveryPolicyLocalCommits  DeliveryPolicy = "LOCAL_COMMITS"
	DeliveryPolicyPullRequests  DeliveryPolicy = "PULL_REQUESTS"
)

type ReviewVerdict string

const (
	ReviewVerdictApproved         ReviewVerdict = "APPROVED"
	ReviewVerdictChangesRequested ReviewVerdict = "CHANGES_REQUESTED"
)

type MessageDeliveryStatus string

const (
	MessageDeliveryQueued    MessageDeliveryStatus = "QUEUED"
	MessageDeliveryDelivered MessageDeliveryStatus = "DELIVERED"
	MessageDeliveryFailed    MessageDeliveryStatus = "FAILED"
)
