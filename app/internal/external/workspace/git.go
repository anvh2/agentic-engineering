package workspace

import (
	"context"
	"time"
)

// Git is the delivery use of this package's Git operations behind methods, so
// the delivery service depends on an interface it can fake at its boundary.
type Git struct{}

// VerifySnapshot proves the repository still holds the reviewed change.
func (Git) VerifySnapshot(ctx context.Context, dir string, reviewed Reviewed) (string, error) {
	return VerifySnapshot(ctx, dir, reviewed)
}

// ExportPatch writes the verified patch to destination.
func (Git) ExportPatch(ctx context.Context, dir string, reviewed Reviewed, destination string) error {
	return ExportPatch(ctx, dir, reviewed, destination)
}

// VerifyPatchFile checks an exported patch against its reviewed digest.
func (Git) VerifyPatchFile(path, sha256sum string) error { return VerifyPatchFile(path, sha256sum) }

// CommitBranch creates the delivery branch commit.
func (Git) CommitBranch(ctx context.Context, dir string, reviewed Reviewed, branch, message string, at time.Time) (string, error) {
	return CommitBranch(ctx, dir, reviewed, branch, message, at)
}

// ResolveRemote picks the remote for a target branch.
func (Git) ResolveRemote(ctx context.Context, dir, targetBranch string) (Remote, error) {
	return ResolveRemote(ctx, dir, targetBranch)
}

// TargetBranch is the branch a delivery is meant for.
func (Git) TargetBranch(ctx context.Context, dir string) (string, error) {
	return TargetBranch(ctx, dir)
}

// Push publishes commit as the remote branch.
func (Git) Push(ctx context.Context, dir string, remote Remote, commit, branch string) error {
	return Push(ctx, dir, remote, commit, branch)
}

// RemoteRef returns the commit a remote ref points to, or "".
func (Git) RemoteRef(ctx context.Context, dir string, remote Remote, ref string) (string, error) {
	return RemoteRef(ctx, dir, remote, ref)
}
