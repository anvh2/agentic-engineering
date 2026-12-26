// Package inspect reads the Git state of a linked repository or an agent
// checkout for the Owner's Workspace and for the evidence the CLI records.
// Every operation is read-only: nothing here stages, commits, checks out or
// refreshes the index.
package inspect

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
)

// MaxChangedFiles bounds one status answer; the rest is reported as truncated.
const MaxChangedFiles = 2000

// ChangedFile is one path that differs from HEAD. Status is the most
// significant change: CONFLICTED, UNTRACKED, ADDED, DELETED, RENAMED, COPIED,
// TYPE_CHANGED or MODIFIED. Staged and Unstaged say where the change sits.
type ChangedFile struct {
	Path     string `json:"path"`
	Original string `json:"original"`
	Status   string `json:"status"`
	Staged   bool   `json:"staged"`
	Unstaged bool   `json:"unstaged"`
}

// Status is the branch and working-tree changes of one checkout at the moment
// it was inspected. Hidden counts changed paths the Workspace does not show
// (credentials, dependencies, dot-files); their names are not returned.
type Status struct {
	Branch      string        `json:"branch"`
	Detached    bool          `json:"detached"`
	Head        string        `json:"head"`
	Upstream    string        `json:"upstream"`
	Ahead       int           `json:"ahead"`
	Behind      int           `json:"behind"`
	Files       []ChangedFile `json:"files"`
	Hidden      int           `json:"hidden"`
	Truncated   bool          `json:"truncated"`
	InspectedAt time.Time     `json:"inspected_at"`
}

var (
	// ErrUnavailable is returned when the directory is not a readable Git checkout.
	ErrUnavailable = errors.New("git status is unavailable for this checkout")
	// ErrTooLarge is returned for a HEAD file above the preview limit.
	ErrTooLarge = errors.New("file at HEAD exceeds the preview limit")
	// ErrBinary is returned for a HEAD file that is not UTF-8 text.
	ErrBinary = errors.New("binary files cannot be previewed")
	// ErrNotCheckout is returned outside the work tree of a Git checkout.
	ErrNotCheckout = errors.New("the directory is not in a git checkout")
	// ErrNoCommit is returned for a checkout without a commit at HEAD.
	ErrNoCommit = errors.New("the checkout has no commit at HEAD")
)

// Checkout is what a checkout says about the work verified in it: the root of
// the repository it belongs to, the commit at HEAD and whether the tree has
// uncommitted changes.
type Checkout struct {
	Root   string
	Commit string
	Dirty  bool
}

// ReadCheckout reads the checkout that holds dir.
func ReadCheckout(ctx context.Context, dir string) (Checkout, error) {
	state, err := workspace.InspectCheckout(ctx, dir)
	if errors.Is(err, workspace.ErrNoWorkTree) {
		return Checkout{}, ErrNotCheckout
	}
	if errors.Is(err, workspace.ErrNoCommit) {
		return Checkout{}, ErrNoCommit
	}
	if err != nil {
		return Checkout{}, cmp.Or(ctx.Err(), err)
	}
	return Checkout(state), nil
}

// ReadStatus inspects root. allowed decides, per slash-separated relative
// path, whether the Workspace may show it.
func ReadStatus(ctx context.Context, root string, allowed func(string) bool) (Status, error) {
	report, err := workspace.InspectStatus(ctx, root, MaxChangedFiles)
	if err != nil {
		if ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		return Status{}, ErrUnavailable
	}
	status := Status{
		Branch: report.Branch, Detached: report.Detached, Head: report.Head, Upstream: report.Upstream,
		Ahead: report.Ahead, Behind: report.Behind, Truncated: report.Truncated,
		Files: make([]ChangedFile, 0, len(report.Entries)), InspectedAt: time.Now().UTC(),
	}
	for _, entry := range report.Entries {
		if !allowed(entry.Path) || (entry.Original != "" && !allowed(entry.Original)) {
			status.Hidden++
			continue
		}
		status.Files = append(status.Files, ChangedFile{
			Path: entry.Path, Original: entry.Original, Status: classify(entry.Index, entry.Worktree),
			Staged: entry.Index != '.' && entry.Index != '?', Unstaged: entry.Worktree != '.',
		})
	}
	return status, nil
}

func classify(index, worktree byte) string {
	switch {
	case index == 'U' || worktree == 'U' || (index == 'A' && worktree == 'A') || (index == 'D' && worktree == 'D'):
		return "CONFLICTED"
	case index == '?':
		return "UNTRACKED"
	}
	letter := index
	if letter == '.' {
		letter = worktree
	}
	switch letter {
	case 'A':
		return "ADDED"
	case 'D':
		return "DELETED"
	case 'R':
		return "RENAMED"
	case 'C':
		return "COPIED"
	case 'T':
		return "TYPE_CHANGED"
	default:
		return "MODIFIED"
	}
}

// ReadHeadFile returns relative as committed at HEAD. found is false when the
// path is new or HEAD does not exist yet.
func ReadHeadFile(ctx context.Context, root, relative string, limit int64) (content string, found bool, err error) {
	blob, found, err := workspace.HeadBlob(ctx, root, relative, limit)
	switch {
	case errors.Is(err, workspace.ErrBlobTooLarge):
		return "", true, ErrTooLarge
	case err != nil:
		if ctx.Err() != nil {
			return "", false, ctx.Err()
		}
		return "", false, ErrUnavailable
	case !found:
		return "", false, nil
	}
	if !utf8.Valid(blob) || strings.ContainsRune(string(blob), 0) {
		return "", true, ErrBinary
	}
	return string(blob), true, nil
}
