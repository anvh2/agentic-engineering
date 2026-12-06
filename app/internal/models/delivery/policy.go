// Package delivery is the domain model of Delivery Management: how one
// accepted execution attempt leaves the isolated workspaces. Acceptance and
// delivery are separate lifecycles. An attempt owns one Group, and the Group
// owns one RepositoryDelivery per changed repository.
package delivery

// Policy says what an accepted execution must do before its issue is Done.
type Policy string

const (
	// KeepIsolated accepts the change without publishing it.
	KeepIsolated Policy = "KEEP_ISOLATED"
	// ExportPatches writes the reviewed change of each repository to a patch file.
	ExportPatches Policy = "EXPORT_PATCHES"
	// LocalCommits commits the reviewed change on a dedicated delivery branch.
	LocalCommits Policy = "LOCAL_COMMITS"
	// PullRequests pushes the delivery branch, opens a draft pull request and,
	// after separate authorization, merges it.
	PullRequests Policy = "PULL_REQUESTS"
)

// Valid reports whether the policy is one of the supported ones.
func (p Policy) Valid() bool {
	return p == KeepIsolated || p == ExportPatches || p == LocalCommits || p == PullRequests
}

// Remote reports whether the policy publishes to a remote and so needs the
// Director's explicit remote authorization.
func (p Policy) Remote() bool { return p == PullRequests }

// OperationKind is one deterministic step of a repository delivery.
type OperationKind string

const (
	// ExportPatch writes the verified patch file.
	ExportPatch OperationKind = "EXPORT_PATCH"
	// Commit creates the delivery branch commit in the repository's object store.
	Commit OperationKind = "COMMIT"
	// Push publishes the delivery branch.
	Push OperationKind = "PUSH"
	// CreatePullRequest opens the draft pull request.
	CreatePullRequest OperationKind = "CREATE_PR"
	// Merge merges the pull request at its exact reviewed head.
	Merge OperationKind = "MERGE"
)

// Operations lists the steps a policy runs before a repository can complete.
// Merge is excluded: it only ever runs on a separate authorization.
func (p Policy) Operations() []OperationKind {
	switch p {
	case ExportPatches:
		return []OperationKind{ExportPatch}
	case LocalCommits:
		return []OperationKind{Commit}
	case PullRequests:
		return []OperationKind{Commit, Push, CreatePullRequest}
	default:
		return nil
	}
}
