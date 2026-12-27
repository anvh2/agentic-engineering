package workspace

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var commitHash = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ValidCommitHash reports whether sha is a full SHA-1 or SHA-256 commit hash
// in lower case, the only form a report or evidence may name.
func ValidCommitHash(sha string) bool { return commitHash.MatchString(sha) }

// CommitExists reports whether the repository at dir holds the commit sha. A
// value that is not a full commit hash is an error and never reaches git, so
// it can not be taken for an option or a revision expression.
func CommitExists(ctx context.Context, dir, sha string) (bool, error) {
	if !ValidCommitHash(sha) {
		return false, fmt.Errorf("%q is not a full commit hash", sha)
	}
	_, err := run(ctx, nil, "-C", dir, "cat-file", "-e", sha+"^{commit}")
	if err == nil {
		return true, nil
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return false, nil
	}
	return false, err
}

var shortCommit = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// FileAt returns the full hash of a commit, which may be given shortened, when
// the repository at dir holds it and the commit holds the file path. It
// returns "" when either is missing. path is relative to the repository.
func FileAt(ctx context.Context, dir, commit, path string) (string, error) {
	if !shortCommit.MatchString(commit) || !fs.ValidPath(path) || path == "." {
		return "", nil
	}
	hash, err := run(ctx, nil, "-C", dir, "rev-parse", "--quiet", "--verify", commit+"^{commit}")
	if err == nil {
		hash = strings.TrimSpace(hash)
		kind, kindErr := run(ctx, nil, "-C", dir, "cat-file", "-t", hash+":"+path)
		if kindErr == nil && strings.TrimSpace(kind) == "blob" {
			return hash, nil
		}
		err = kindErr
	}
	var exit *exec.ExitError
	if err == nil || ctx.Err() == nil && errors.As(err, &exit) {
		return "", nil
	}
	return "", errors.Join(ctx.Err(), err)
}

var (
	// ErrBlobTooLarge reports a HEAD blob above the caller's limit.
	ErrBlobTooLarge = errors.New("file at HEAD exceeds the preview limit")
	// ErrNoWorkTree reports a directory outside the work tree of a Git checkout.
	ErrNoWorkTree = errors.New("the directory is not in a Git work tree")
	// ErrNoCommit reports a checkout without a commit at HEAD.
	ErrNoCommit = errors.New("the checkout has no commit at HEAD")
)

// CheckoutState is the repository, HEAD commit and dirty flag of one checkout.
type CheckoutState struct {
	Root   string
	Commit string
	Dirty  bool
}

// callerEnv holds the caller's own git settings.
// The runner's filtered environment drops the variables that move git's
// configuration and global excludes; without them a dirty state or a file list
// would not follow what the caller's git says.
func callerEnv() map[string]string {
	env := map[string]string{}
	for _, name := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_SYSTEM", "XDG_CONFIG_HOME"} {
		if value, ok := os.LookupEnv(name); ok {
			env[name] = value
		}
	}
	return env
}

// InspectCheckout reads the checkout that holds dir. Dirty is what git status
// reports under the checkout's own configuration. A linked worktree belongs to
// the repository that owns its common Git directory; a checkout whose common
// directory is not named .git (a submodule, a separate Git directory) is its
// own root.
func InspectCheckout(ctx context.Context, dir string) (CheckoutState, error) {
	env := callerEnv()
	top, err := run(ctx, env, "-C", dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return CheckoutState{}, fmt.Errorf("%w: %w", ErrNoWorkTree, err)
	}
	state := CheckoutState{Root: strings.TrimSpace(top)}
	common, err := run(ctx, env, "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if gitDir := strings.TrimSpace(common); err == nil && filepath.Base(gitDir) == ".git" {
		state.Root = filepath.Dir(gitDir)
	}
	head, err := run(ctx, env, "-C", dir, "rev-parse", "HEAD")
	if err != nil {
		return CheckoutState{}, fmt.Errorf("%w: %w", ErrNoCommit, err)
	}
	state.Commit = strings.ToLower(strings.TrimSpace(head))
	// Only whether status prints anything matters, so its size never fails the read.
	status := &cappedBuffer{limit: 1, truncate: true}
	if err := runTo(ctx, env, status, "-C", dir, "status", "--porcelain"); err != nil {
		// The CLI prints this text, so it names the query that failed.
		return CheckoutState{}, fmt.Errorf("git status: %s", strings.TrimPrefix(err.Error(), "git: "))
	}
	state.Dirty = status.buf.Len() > 0
	return state, nil
}

// StatusEntry is one changed path. Index and Worktree are porcelain status
// letters ('M', 'A', 'D', 'R', 'C', 'T', 'U', '?' or '.' for unchanged).
type StatusEntry struct {
	Path     string
	Original string
	Index    byte
	Worktree byte
}

// StatusReport is the branch and changed paths of one checkout.
type StatusReport struct {
	Branch    string
	Detached  bool
	Head      string
	Upstream  string
	Ahead     int
	Behind    int
	Entries   []StatusEntry
	Truncated bool
}

// InspectStatus reads the branch and changed paths of the checkout at dir,
// excluding runtime worktrees kept below it. At most limit entries are kept.
func InspectStatus(ctx context.Context, dir string, limit int) (StatusReport, error) {
	out, err := run(ctx, nil, "-C", dir, "status", "--porcelain=v2", "-z", "--branch",
		"--untracked-files=all", "--ignore-submodules=dirty", "--", ".", ":(exclude,top,glob).worktrees/**")
	if err != nil {
		return StatusReport{}, fmt.Errorf("inspect checkout status: %w", err)
	}
	return parseStatus(out, limit), nil
}

func parseStatus(out string, limit int) StatusReport {
	report := StatusReport{Entries: []StatusEntry{}}
	reader := statusReader{report: &report, each: func(entry StatusEntry) {
		if len(report.Entries) >= limit {
			report.Truncated = true
			return
		}
		report.Entries = append(report.Entries, entry)
	}}
	for record := range strings.SplitSeq(out, "\x00") {
		reader.record(record)
	}
	return report
}

// statusReader reads porcelain v2 records one at a time: branch headers go into
// report and each changed path is passed to each.
type statusReader struct {
	report *StatusReport
	each   func(StatusEntry)
	// renamed holds a rename until its source, the next record, arrives.
	renamed        StatusEntry
	awaitingSource bool
	valid          bool
}

func (r *statusReader) record(record string) {
	if r.awaitingSource {
		r.awaitingSource = false
		r.renamed.Original = record
		if r.valid {
			r.each(r.renamed)
		}
		return
	}
	if record == "" {
		return
	}
	if header, ok := strings.CutPrefix(record, "# "); ok {
		parseBranchHeader(r.report, header)
		return
	}
	entry, renamed, ok := parseStatusEntry(record)
	if renamed {
		r.renamed, r.awaitingSource, r.valid = entry, true, ok
		return
	}
	if ok {
		r.each(entry)
	}
}

func parseBranchHeader(report *StatusReport, header string) {
	key, value, _ := strings.Cut(header, " ")
	switch key {
	case "branch.oid":
		if value != "(initial)" {
			report.Head = value
		}
	case "branch.head":
		if value == "(detached)" {
			report.Detached = true
		} else {
			report.Branch = value
		}
	case "branch.upstream":
		report.Upstream = value
	case "branch.ab":
		for _, field := range strings.Fields(value) {
			n, err := strconv.Atoi(field[1:])
			if err != nil {
				continue
			}
			if field[0] == '+' {
				report.Ahead = n
			} else if field[0] == '-' {
				report.Behind = n
			}
		}
	}
}

// parseStatusEntry decodes one porcelain v2 record. renamed reports that the
// rename source follows as the next NUL-separated record.
func parseStatusEntry(record string) (entry StatusEntry, renamed, ok bool) {
	switch record[0] {
	case '?':
		if len(record) < 3 {
			return entry, false, false
		}
		return StatusEntry{Path: record[2:], Index: '?', Worktree: '?'}, false, true
	case '1', '2', 'u':
		// Field counts before the path: ordinary 8, rename 9, unmerged 10.
		fields := map[byte]int{'1': 8, '2': 9, 'u': 10}[record[0]]
		parts := strings.SplitN(record, " ", fields+1)
		if len(parts) != fields+1 || len(parts[1]) != 2 {
			return entry, record[0] == '2', false
		}
		return StatusEntry{Path: parts[fields], Index: parts[1][0], Worktree: parts[1][1]}, record[0] == '2', true
	}
	return entry, false, false
}

// HeadBlob reads relative (slash-separated, relative to the checkout root) as
// committed at HEAD. found is false when HEAD or the path does not exist.
func HeadBlob(ctx context.Context, dir, relative string, limit int64) (content []byte, found bool, err error) {
	object := "HEAD:" + relative
	size, err := run(ctx, nil, "-C", dir, "cat-file", "-s", object)
	if err != nil {
		// cat-file reports a missing path, an unborn HEAD and a bad revision
		// the same way; none of them is a failure of the inspection.
		return nil, false, nil
	}
	n, err := strconv.ParseInt(strings.TrimSpace(size), 10, 64)
	if err != nil {
		return nil, false, fmt.Errorf("read blob size: %w", err)
	}
	if n > limit {
		return nil, true, ErrBlobTooLarge
	}
	kind, err := run(ctx, nil, "-C", dir, "cat-file", "-t", object)
	if err != nil || strings.TrimSpace(kind) != "blob" {
		return nil, false, nil
	}
	blob, err := run(ctx, nil, "-C", dir, "cat-file", "blob", object)
	if err != nil {
		return nil, true, fmt.Errorf("read blob: %w", err)
	}
	return []byte(blob), true, nil
}
