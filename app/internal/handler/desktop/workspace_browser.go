package desktop

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
)

const (
	maxWorkspaceDirectoryEntries = 500
	maxWorkspacePreviewBytes     = 256 * 1024
)

type WorkspaceEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Directory bool   `json:"directory"`
	Size      int64  `json:"size"`
}

type WorkspaceDirectory struct {
	Path      string           `json:"path"`
	Entries   []WorkspaceEntry `json:"entries"`
	Truncated bool             `json:"truncated"`
}

type WorkspaceFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int64  `json:"size"`
}

// Workspace browsing is an owner-only, read-only desktop operation. Resolve
// the linked repository from the authoritative project registry on every call;
// the frontend never supplies a filesystem root or agent worktree path.
func (r *IssueRuntime) ListWorkspaceFiles(projectID, repositoryID int64, relative string) (WorkspaceDirectory, error) {
	projects, err := r.ListProjects()
	if err != nil {
		return WorkspaceDirectory{}, err
	}
	directory, err := linkedWorkspaceRoot(projects, projectID, repositoryID)
	if err != nil {
		return WorkspaceDirectory{}, err
	}
	return listWorkspaceDirectory(directory, relative)
}

func (r *IssueRuntime) ReadWorkspaceFile(projectID, repositoryID int64, relative string) (WorkspaceFile, error) {
	projects, err := r.ListProjects()
	if err != nil {
		return WorkspaceFile{}, err
	}
	directory, err := linkedWorkspaceRoot(projects, projectID, repositoryID)
	if err != nil {
		return WorkspaceFile{}, err
	}
	return readWorkspaceFile(directory, relative)
}

func linkedWorkspaceRoot(projects []projectapi.Project, projectID, repositoryID int64) (string, error) {
	if projectID > 0 && repositoryID > 0 {
		for _, project := range projects {
			if project.ID != projectID {
				continue
			}
			for _, repo := range project.Repositories {
				if repo.ID == repositoryID && filepath.IsAbs(repo.LocalPath) {
					return filepath.Clean(repo.LocalPath), nil
				}
			}
		}
	}
	return "", errors.New("repository is not linked to this project")
}

// Exclude generated dependencies, runtime worktrees, hidden credentials and
// Git internals from both listing and direct reads. Explicitly allow common
// source-control configuration files. This is not a secret scanner.
func workspaceNameAllowed(name string) bool {
	lower := strings.ToLower(name)
	if strings.ContainsAny(name, "\\:\r\n\t") || !utf8.ValidString(name) {
		return false
	}
	switch lower {
	case "node_modules", "dist", "build", "target", "credentials.json", "secrets.json", "id_rsa", "id_ed25519":
		return false
	case ".github", ".gitignore", ".gitattributes", ".editorconfig", ".golangci.yml", ".golangci.yaml":
		return true
	}
	if strings.HasPrefix(lower, ".") {
		return false
	}
	switch filepath.Ext(lower) {
	case ".pem", ".key", ".p12", ".pfx", ".keystore":
		return false
	}
	return true
}

func workspaceRelative(relative string, allowRoot bool) (string, error) {
	if allowRoot && relative == "" {
		return ".", nil
	}
	if relative == "." || !fs.ValidPath(relative) || !filepath.IsLocal(filepath.FromSlash(relative)) {
		return "", errors.New("invalid workspace-relative path")
	}
	for _, part := range strings.Split(relative, "/") {
		if !workspaceNameAllowed(part) {
			return "", errors.New("this path is excluded from workspace browsing")
		}
	}
	return filepath.FromSlash(relative), nil
}

// os.Root constrains filesystem resolution even if a path is replaced between
// validation and opening. Reject symlinks as well: showing their target is not
// part of the owner repository file browser's contract.
func workspaceOpen(root *os.Root, relative string, directory bool) (*os.File, error) {
	name, err := workspaceRelative(relative, directory)
	if err != nil {
		return nil, err
	}
	current := "."
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := root.Lstat(current)
		if err != nil {
			return nil, errors.New("workspace path unavailable")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("symbolic links are not opened in Workspace")
		}
		if current != name && !info.IsDir() {
			return nil, errors.New("invalid workspace directory")
		}
		if current == name && ((directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular())) {
			return nil, errors.New("workspace path has an unsupported type")
		}
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, errors.New("workspace path unavailable")
	}
	info, err := file.Stat()
	if err != nil || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		file.Close()
		return nil, errors.New("workspace path has an unsupported type")
	}
	return file, nil
}

func listWorkspaceDirectory(directory, relative string) (WorkspaceDirectory, error) {
	result := WorkspaceDirectory{Path: relative, Entries: []WorkspaceEntry{}}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return result, errors.New("linked repository is unavailable")
	}
	defer root.Close()
	folder, err := workspaceOpen(root, relative, true)
	if err != nil {
		return result, err
	}
	defer folder.Close()
	entries, err := folder.ReadDir(maxWorkspaceDirectoryEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return result, errors.New("workspace directory could not be read")
	}
	result.Truncated = len(entries) > maxWorkspaceDirectoryEntries
	if result.Truncated {
		entries = entries[:maxWorkspaceDirectoryEntries]
	}
	for _, entry := range entries {
		if !workspaceNameAllowed(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		result.Entries = append(result.Entries, WorkspaceEntry{
			Name: entry.Name(), Path: path.Join(relative, entry.Name()),
			Directory: info.IsDir(), Size: info.Size(),
		})
	}
	slices.SortFunc(result.Entries, func(a, b WorkspaceEntry) int {
		if a.Directory != b.Directory {
			if a.Directory {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return result, nil
}

func readWorkspaceFile(directory, relative string) (WorkspaceFile, error) {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return WorkspaceFile{}, errors.New("linked repository is unavailable")
	}
	defer root.Close()
	file, err := workspaceOpen(root, relative, false)
	if err != nil {
		return WorkspaceFile{}, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxWorkspacePreviewBytes+1))
	if err != nil {
		return WorkspaceFile{}, errors.New("workspace file could not be read")
	}
	if len(content) > maxWorkspacePreviewBytes {
		return WorkspaceFile{}, errors.New("file exceeds the 256 KiB preview limit")
	}
	if !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return WorkspaceFile{}, errors.New("binary files cannot be previewed")
	}
	return WorkspaceFile{Path: relative, Content: string(content), Size: int64(len(content))}, nil
}
