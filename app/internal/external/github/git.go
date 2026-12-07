package github

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

type Client struct {
	directory   string
	syncTimeout time.Duration
	refsTimeout time.Duration
	syncSlot    chan struct{}
	maxBytes    int64
}

// DefaultMaxBytes bounds a synced knowledge checkout, .git included (SEC-09).
const DefaultMaxBytes = 64 << 20

// blobLimit asks the server to leave out any single file larger than the
// per-document limit, so an oversized blob is never downloaded.
const blobLimit = "--filter=blob:limit=2m"

// WithMaxBytes sets the checkout size quota. A non-positive value keeps the default.
func (c *Client) WithMaxBytes(n int64) *Client {
	if n > 0 {
		c.maxBytes = n
	}
	return c
}

var (
	// ErrTooLarge reports a checkout that exceeds the download quota.
	ErrTooLarge = errors.New("knowledge source exceeds the download size limit")
	// ErrInvalidURL reports a knowledge source that is not a github.com repository URL.
	ErrInvalidURL = errors.New("not an HTTPS github.com repository URL")
	// ErrInvalidRef reports a branch or tag name Git cannot use.
	ErrInvalidRef = errors.New("invalid Git branch or tag")
)

// checkoutSize adds up the regular files under dir, stopping once limit is passed.
func checkoutSize(ctx context.Context, dir string, limit int64) (int64, error) {
	var total int64
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		if total > limit {
			return ErrTooLarge
		}
		return nil
	})
	return total, err
}

func New(directory string, syncTimeout, refsTimeout time.Duration) *Client {
	return &Client{
		directory:   directory,
		syncTimeout: syncTimeout,
		refsTimeout: refsTimeout,
		syncSlot:    make(chan struct{}, 1),
		maxBytes:    DefaultMaxBytes,
	}
}

func ParseURL(raw string) (string, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", fmt.Errorf("%w: enter an HTTPS github.com repository URL", ErrInvalidURL)
	}
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	valid := regexp.MustCompile("^[A-Za-z0-9_.-]+$")
	if len(parts) < 2 || !valid.MatchString(parts[0]) || !valid.MatchString(strings.TrimSuffix(parts[1], ".git")) {
		return "", "", fmt.Errorf("%w: invalid GitHub owner/repository", ErrInvalidURL)
	}
	repo := "https://github.com/" + parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
	ref := "main"
	if len(parts) > 2 {
		if len(parts) > 3 && parts[2] == "tree" {
			ref = strings.Join(parts[3:], "/")
		} else if len(parts) > 4 && parts[2] == "releases" && parts[3] == "tag" {
			ref = strings.Join(parts[4:], "/")
		} else {
			return "", "", fmt.Errorf("%w: use a repository URL, /tree/<branch>, or /releases/tag/<tag>", ErrInvalidURL)
		}
	}
	if err := validateKnowledgeRef(ref); err != nil {
		return "", "", err
	}
	return repo, ref, nil
}

func validateKnowledgeRef(ref string) error {
	if len(ref) == 0 || len(ref) > 255 || strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".lock") {
		return ErrInvalidRef
	}
	for _, part := range strings.Split(ref, "/") {
		if part == "." || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".") {
			return ErrInvalidRef
		}
	}
	for _, ch := range ref {
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || strings.ContainsRune("_./-", ch)) {
			return ErrInvalidRef
		}
	}
	return nil
}

// Sync updates a cached GitHub checkout for the requested branch or tag.
func (c *Client) Sync(ctx context.Context, rawURL, selectedRef string) (root, ref string, err error) {
	repo, ref, err := ParseURL(rawURL)
	if err != nil {
		return "", "", err
	}
	if selectedRef != "" {
		if err := validateKnowledgeRef(selectedRef); err != nil {
			return "", "", err
		}
		ref = selectedRef
	}
	ctx, cancel := context.WithTimeout(ctx, c.syncTimeout)
	defer cancel()
	select {
	case c.syncSlot <- struct{}{}:
		defer func() { <-c.syncSlot }()
	case <-ctx.Done():
		return "", "", ctx.Err()
	}

	if err := os.MkdirAll(c.directory, 0700); err != nil {
		return "", "", err
	}
	folder := fmt.Sprintf("%x", sha256.Sum256([]byte(repo+"\x00"+ref)))
	root = filepath.Join(c.directory, folder)
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		temp, tempErr := os.MkdirTemp(c.directory, "clone-*")
		if tempErr != nil {
			return "", "", tempErr
		}
		defer func() {
			if cleanupErr := os.RemoveAll(temp); cleanupErr != nil {
				err = errors.Join(err, fmt.Errorf("remove temporary Git checkout: %w", cleanupErr))
			}
		}()
		target := filepath.Join(temp, "repo")
		if _, err := command(ctx, "clone", "--depth=1", blobLimit, "--branch", ref, "--quiet", repo+".git", target); err != nil {
			return "", "", fmt.Errorf("clone GitHub source: %w", err)
		}
		if _, err := checkoutSize(ctx, target, c.maxBytes); err != nil {
			return "", "", fmt.Errorf("clone GitHub source: %w", err)
		}
		if err := os.Rename(target, root); err != nil {
			return "", "", err
		}
		return root, ref, nil
	}
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", errors.New("GitHub cache path is not a directory")
	}
	if _, err := command(ctx, "-C", root, "fetch", "--quiet", "--depth=1", blobLimit, repo+".git", ref); err != nil {
		return "", "", fmt.Errorf("fetch GitHub source: %w", err)
	}
	// The working tree still holds the previous good revision until the reset.
	if _, err := checkoutSize(ctx, root, c.maxBytes); err != nil {
		return "", "", fmt.Errorf("fetch GitHub source: %w", err)
	}
	if _, err := command(ctx, "-C", root, "reset", "--hard", "FETCH_HEAD"); err != nil {
		return "", "", fmt.Errorf("refresh GitHub checkout: %w", err)
	}
	return root, ref, nil
}

type GitRef struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// ListGitRefs uses read-only Git discovery; it does not checkout or run repository scripts.
func (c *Client) ListRefs(ctx context.Context, rawURL string) ([]GitRef, error) {
	repo, _, err := ParseURL(rawURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, c.refsTimeout)
	defer cancel()
	out, err := command(ctx, "ls-remote", "--refs", "--heads", "--tags", repo+".git")
	if err != nil {
		return nil, fmt.Errorf("cannot list Git branches/tags: %w", err)
	}
	refs := make([]GitRef, 0, 64)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		kind, name := "", ""
		if strings.HasPrefix(fields[1], "refs/heads/") {
			kind = "branch"
			name = strings.TrimPrefix(fields[1], "refs/heads/")
		}
		if strings.HasPrefix(fields[1], "refs/tags/") {
			kind = "tag"
			name = strings.TrimPrefix(fields[1], "refs/tags/")
		}
		if kind != "" && validateKnowledgeRef(name) == nil {
			refs = append(refs, GitRef{Name: name, Kind: kind})
		}
		if len(refs) >= 1000 {
			break
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Kind != refs[j].Kind {
			return refs[i].Kind < refs[j].Kind
		}
		return refs[i].Name < refs[j].Name
	})
	return refs, nil
}

// Revision reports the checked-out Git commit of a knowledge pack, if present.
func Revision(ctx context.Context, directory string) (string, error) {
	_, err := os.Stat(filepath.Join(directory, ".git"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	out, err := command(ctx, "-C", directory, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("resolve knowledge revision: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func command(ctx context.Context, args ...string) ([]byte, error) {
	flags := []string{
		"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
		"-c", "http.sslVerify=true", "-c", "http.followRedirects=false",
	}
	cmd := exec.CommandContext(ctx, "git", append(flags, args...)...)
	cmd.Env = agent.CleanEnv(map[string]string{
		"GIT_TERMINAL_PROMPT": "0",
		"GIT_ALLOW_PROTOCOL":  "https",
	})
	cmd.Stderr = io.Discard
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	const maxOutput = 2 << 20
	var output bytes.Buffer
	_, readErr := output.ReadFrom(io.LimitReader(pipe, maxOutput+1))
	if readErr != nil || output.Len() > maxOutput {
		closeErr := pipe.Close()
		if readErr == nil {
			readErr = errors.New("git output exceeds the size limit")
		}
		return nil, errors.Join(readErr, closeErr, cmd.Wait())
	}
	return output.Bytes(), cmd.Wait()
}
