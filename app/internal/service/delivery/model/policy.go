package delivery

type Policy string

const (
	KeepIsolated  Policy = "KEEP_ISOLATED"
	ExportPatches Policy = "EXPORT_PATCHES"
	LocalCommits  Policy = "LOCAL_COMMITS"
	PullRequests  Policy = "PULL_REQUESTS"
)

func (p Policy) Valid() bool {
	return p == KeepIsolated || p == ExportPatches || p == LocalCommits || p == PullRequests
}

func (p Policy) Remote() bool { return p == PullRequests }

type OperationKind string

const (
	ExportPatch       OperationKind = "EXPORT_PATCH"
	Commit            OperationKind = "COMMIT"
	Push              OperationKind = "PUSH"
	CreatePullRequest OperationKind = "CREATE_PR"
)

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
