package workspace

import (
	"context"
	"time"
)

type Git struct{}

func (Git) VerifySnapshot(ctx context.Context, dir string, reviewed Reviewed) (string, error) {
	return VerifySnapshot(ctx, dir, reviewed)
}

func (Git) ExportPatch(ctx context.Context, dir string, reviewed Reviewed, destination string) error {
	return ExportPatch(ctx, dir, reviewed, destination)
}

func (Git) VerifyPatchFile(path, sha256sum string) error { return VerifyPatchFile(path, sha256sum) }

func (Git) CommitBranch(ctx context.Context, dir string, reviewed Reviewed, branch, message string, at time.Time) (string, error) {
	return CommitBranch(ctx, dir, reviewed, branch, message, at)
}

func (Git) ResolveRemote(ctx context.Context, dir, targetBranch string) (Remote, error) {
	return ResolveRemote(ctx, dir, targetBranch)
}

func (Git) TargetBranch(ctx context.Context, dir string) (string, error) {
	return TargetBranch(ctx, dir)
}

func (Git) Contains(ctx context.Context, dir, commit, branch string) (bool, error) {
	return Contains(ctx, dir, commit, branch)
}

func (Git) Push(ctx context.Context, dir string, remote Remote, commit, branch string) error {
	return Push(ctx, dir, remote, commit, branch)
}

func (Git) RemoteRef(ctx context.Context, dir string, remote Remote, ref string) (string, error) {
	return RemoteRef(ctx, dir, remote, ref)
}
