package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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
// yet, and if so how many files a first commit would record and what it
// would leave out (see leftOut). It changes nothing.
func FirstCommitPending(ctx context.Context, root string) (files int, secrets []string, pending bool, err error) {
	if _, err := run(ctx, nil, "-C", root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		return 0, nil, false, nil
	}
	names, err := untrackedNames(ctx, root)
	if err != nil {
		return 0, nil, false, err
	}
	secrets = leftOut(root, names)
	for _, name := range names {
		if !slices.ContainsFunc(secrets, func(out string) bool {
			return name == out || strings.HasPrefix(name, out) && strings.HasSuffix(out, "/")
		}) {
			files++
		}
	}
	return files, secrets, true, nil
}

func untrackedFiles(ctx context.Context, root string) (int, error) {
	names, err := untrackedNames(ctx, root)
	return len(names), err
}

func untrackedNames(ctx context.Context, root string) ([]string, error) {
	out, err := run(ctx, nil, "-C", root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", root, err)
	}
	var names []string
	for _, name := range strings.Split(out, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// secretName matches file names that usually hold credentials. Example and
// template files (.env.example) are meant to be committed and do not match.
var secretName = regexp.MustCompile(`^(\.env(\..+)?|.*\.(pem|key|p12|pfx|keystore|jks)|id_(rsa|dsa|ecdsa|ed25519)|\.netrc|credentials\.json|service-account.*\.json)$`)

var secretTemplate = regexp.MustCompile(`\.(example|sample|template|dist)$`)

// configWithCredentials matches the package manager configs that hold a
// registry setting or a credential; only the second makes them secret.
var configWithCredentials = map[string]*regexp.Regexp{
	".npmrc":  regexp.MustCompile(`(?im)(_auth|_authtoken|_password|username|email)\s*=`),
	".pypirc": regexp.MustCompile(`(?im)^\s*(password|username)\s*[=:]`),
}

// generatedFolders are dependency and build output folders that a project
// without a .gitignore would otherwise put in its first commit.
var generatedFolders = []string{"node_modules", "dist", ".next", ".nuxt", ".turbo", ".venv", "venv", "__pycache__", ".pytest_cache", ".mypy_cache", "coverage"}

// leftOut lists what a first commit leaves out of names (the untracked files
// of root): files that look like secrets, and, when root has no .gitignore,
// generated folders at its top, each named with a trailing slash.
func leftOut(root string, names []string) []string {
	var out []string
	for _, name := range names {
		base := path.Base(name)
		if secretTemplate.MatchString(base) {
			continue
		}
		if pattern, ok := configWithCredentials[base]; ok {
			if body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err == nil && pattern.Match(body) {
				out = append(out, name)
			}
			continue
		}
		if secretName.MatchString(base) {
			out = append(out, name)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".gitignore")); errors.Is(err, os.ErrNotExist) {
		for _, folder := range generatedFolders {
			if slices.ContainsFunc(names, func(name string) bool { return strings.HasPrefix(name, folder+"/") }) {
				out = append(out, folder+"/")
			}
		}
	}
	return out
}

// secretFiles lists what a first commit would leave out. It changes nothing.
func secretFiles(ctx context.Context, root string) ([]string, error) {
	names, err := untrackedNames(ctx, root)
	if err != nil {
		return nil, err
	}
	return leftOut(root, names), nil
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
	lines := "\n# Left out of the first commit by Antra: secrets and generated folders.\n"
	for _, name := range secrets {
		if folder, ok := strings.CutSuffix(name, "/"); ok {
			lines += "/" + escapeExclude(folder) + "/\n"
			continue
		}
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
