package knowledge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
)

const (
	maxManifestBytes = 1 << 20
	maxDocumentBytes = 2 << 20
	maxSelectedBytes = 32 << 20
)

type GitSource interface {
	Sync(context.Context, string, string) (string, string, error)
	ListRefs(context.Context, string) ([]github.GitRef, error)
}

// The GitHub source's refusals, re-exported so the desktop boundary can tell
// the Director what to correct without depending on the GitHub client.
var (
	ErrInvalidURL = github.ErrInvalidURL
	ErrInvalidRef = github.ErrInvalidRef
	ErrTooLarge   = github.ErrTooLarge
)

// Source manages the cached and imported knowledge sources.
type Source struct {
	cacheDir string
	git      GitSource
}

func NewSource(cacheDir string, git GitSource) *Source {
	return &Source{cacheDir: cacheDir, git: git}
}

func (s *Source) SyncRepository(ctx context.Context, url, selectedRef, manifest string) (KnowledgePack, error) {
	if manifest != "" && manifest != "manifest.json" {
		return KnowledgePack{}, errors.New("GitHub source requires root manifest.json")
	}
	root, ref, err := s.git.Sync(ctx, url, selectedRef)
	if err != nil {
		return KnowledgePack{}, err
	}
	p, err := LoadLocal(ctx, root)
	if err != nil {
		return p, err
	}
	repo, _, err := github.ParseURL(url)
	if err != nil {
		return KnowledgePack{}, err
	}
	p.Ref = ref
	p.Repository = repo
	return p, nil
}

func (s *Source) ListGitRefs(ctx context.Context, url string) ([]github.GitRef, error) {
	return s.git.ListRefs(ctx, url)
}

// readFile checks the open descriptor and confines symlink resolution to the
// pack directory. Nonblocking open also lets us reject a named pipe safely.
func readFile(root *os.Root, path string, limit int64) (_ []byte, err error) {
	clean, err := safeKnowledgeRelativePath(path)
	if err != nil {
		return nil, err
	}
	file, err := root.OpenFile(clean, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("close knowledge file: %w", closeErr))
		}
	}()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > limit {
		return nil, errors.New("knowledge file must be a regular file within the size limit")
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, errors.New("knowledge file exceeds the size limit")
	}
	return raw, nil
}

func closeRoot(root *os.Root, cause error) error {
	if err := root.Close(); err != nil {
		return errors.Join(cause, fmt.Errorf("close knowledge root %s: %w", filepath.Base(root.Name()), err))
	}
	return cause
}
