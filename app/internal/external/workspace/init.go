package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	ErrAlreadyRepository = errors.New("the folder is already inside a Git repository")
	ErrHasCommits        = errors.New("the repository already has commits")
)

// Initialize runs git init in an existing folder that is not inside any Git
// checkout, so a non-Git project folder can be linked. It commits nothing:
// what goes into the first commit is the Owner's decision (see
// CommitInitial). It returns the repository root, how many files a first
// commit would record (what Git would add with .gitignore applied), and the
// files left out because they look like secrets (.env files, private keys,
// credential files): those are listed in .git/info/exclude, which stays
// local, so the first commit and every worktree leave them out while they
// stay on disk.
func Initialize(ctx context.Context, path string) (root string, files int, excluded []string, err error) {
	root, err = initialize(ctx, path)
	if err != nil {
		return "", 0, nil, err
	}
	excluded, err = excludeSecrets(ctx, root)
	if err != nil {
		return "", 0, nil, err
	}
	files, err = untrackedFiles(ctx, root)
	if err != nil {
		return "", 0, nil, err
	}
	return root, files, excluded, nil
}

func initialize(ctx context.Context, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrNotRepository, path)
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%s does not exist: %w", path, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a folder", path)
	}
	if top, err := run(ctx, nil, "-C", root, "rev-parse", "--show-toplevel"); err == nil {
		return "", fmt.Errorf("%w: %s", ErrAlreadyRepository, strings.TrimSpace(top))
	}
	if _, err := run(ctx, nil, "-C", root, "init", "--quiet"); err != nil {
		return "", fmt.Errorf("initialize Git in %s: %w", root, err)
	}
	return root, nil
}

// CommitInitial records every file Git does not ignore in the first commit of
// a repository that has none yet, so agents have a commit to start their
// worktrees from. It refuses a repository that already has commits.
func CommitInitial(ctx context.Context, root, message string) (string, error) {
	if _, err := run(ctx, nil, "-C", root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		return "", ErrHasCommits
	}
	// A repository linked without a commit, or one whose first commit failed,
	// gets the same protection as one Antra initialized.
	if _, err := excludeSecrets(ctx, root); err != nil {
		return "", err
	}
	if _, err := run(ctx, nil, "-C", root, "add", "--all"); err != nil {
		return "", fmt.Errorf("stage the files of %s: %w", root, err)
	}
	if _, err := run(ctx, nil, "-C", root, "commit", "--quiet", "--allow-empty", "-m", message); err != nil {
		return "", fmt.Errorf("record the first commit of %s (set user.name and user.email with git config if Git asks for an identity): %w", root, err)
	}
	head, err := run(ctx, nil, "-C", root, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(head), nil
}

// FirstCommitPending reports whether the repository at root has no commit
// yet, and if so how many files a first commit would record and which files
// it would leave out because they look like secrets. It changes nothing.
func FirstCommitPending(ctx context.Context, root string) (files int, secrets []string, pending bool, err error) {
	if _, err := run(ctx, nil, "-C", root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		return 0, nil, false, nil
	}
	if secrets, err = secretFiles(ctx, root); err != nil {
		return 0, nil, false, err
	}
	if files, err = untrackedFiles(ctx, root); err != nil {
		return 0, nil, false, err
	}
	return files - len(secrets), secrets, true, nil
}

func untrackedFiles(ctx context.Context, root string) (int, error) {
	out, err := run(ctx, nil, "-C", root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, fmt.Errorf("list the files of %s: %w", root, err)
	}
	return strings.Count(out, "\x00"), nil
}

// secretName matches file names that usually hold credentials. Example and
// template files (.env.example) are meant to be committed and do not match.
var secretName = regexp.MustCompile(`^(\.env(\..+)?|.*\.(pem|key|p12|pfx|keystore|jks)|id_(rsa|dsa|ecdsa|ed25519)|\.npmrc|\.pypirc|\.netrc|credentials\.json|service-account.*\.json)$`)

var secretTemplate = regexp.MustCompile(`\.(example|sample|template|dist)$`)

// secretFiles lists the files a first commit would record that look like
// secrets. It changes nothing.
func secretFiles(ctx context.Context, root string) ([]string, error) {
	out, err := run(ctx, nil, "-C", root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", root, err)
	}
	var secrets []string
	for _, name := range strings.Split(out, "\x00") {
		base := path.Base(name)
		if name != "" && secretName.MatchString(base) && !secretTemplate.MatchString(base) {
			secrets = append(secrets, name)
		}
	}
	return secrets, nil
}

// excludeSecrets lists the secret-looking files in .git/info/exclude. Once
// listed, Git no longer offers them, so a second call adds nothing.
func excludeSecrets(ctx context.Context, root string) ([]string, error) {
	secrets, err := secretFiles(ctx, root)
	if err != nil || len(secrets) == 0 {
		return nil, err
	}
	gitDir, err := run(ctx, nil, "-C", root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, err
	}
	exclude := filepath.Join(strings.TrimSpace(gitDir), "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	lines := "\n# Left out of the first commit by Antra: these look like secrets.\n"
	for _, name := range secrets {
		lines += "/" + escapeExclude(name) + "\n"
	}
	_, werr := file.WriteString(lines)
	return secrets, errors.Join(werr, file.Close())
}

// escapeExclude quotes the characters a gitignore pattern treats specially,
// so a file name matches only itself.
func escapeExclude(name string) string {
	var b strings.Builder
	for _, r := range name {
		if strings.ContainsRune(`\*?[]!# `, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
