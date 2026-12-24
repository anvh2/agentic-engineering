package desktop

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestLinkedWorkspaceRoot(t *testing.T) {
	root := t.TempDir()
	projects := []projectapi.Project{
		{Project: models.Project{ID: 1}, Repositories: []models.Repository{{ID: 5, LocalPath: root}}},
		{Project: models.Project{ID: 2}, Repositories: []models.Repository{{ID: 6, LocalPath: t.TempDir()}}},
	}
	if got, err := linkedWorkspaceRoot(projects, 1, 5); err != nil || got != root {
		t.Fatalf("linked workspace = %q, %v", got, err)
	}
	for _, ids := range [][2]int64{{2, 5}, {1, 6}, {0, 5}, {1, 0}} {
		if _, err := linkedWorkspaceRoot(projects, ids[0], ids[1]); err == nil {
			t.Fatalf("accepted out-of-scope ids %v", ids)
		}
	}
}

func TestWorkspaceBrowserReadOnly(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(root, "src"), "main.go", "package main\n")
	write(root, ".env", "not for preview")
	write(root, "private.pem", "excluded")
	write(root, "binary", "\x00")
	write(root, "large", strings.Repeat("a", maxWorkspacePreviewBytes+1))
	write(outside, "outside.txt", "outside")
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	list, err := listWorkspaceDirectory(root, "")
	if err != nil || list.Truncated || len(list.Entries) != 3 || list.Entries[0].Path != "src" {
		t.Fatalf("root entries = %+v, %v", list, err)
	}
	child, err := listWorkspaceDirectory(root, "src")
	if err != nil || len(child.Entries) != 1 || child.Entries[0].Path != "src/main.go" {
		t.Fatalf("child entries = %+v, %v", child, err)
	}
	file, err := readWorkspaceFile(root, "src/main.go")
	if err != nil || file.Content != "package main\n" {
		t.Fatalf("file = %+v, %v", file, err)
	}
	for _, file := range []string{"../outside.txt", "/etc/passwd", "escape/outside.txt", ".env", "private.pem", "binary", "large", "src"} {
		if _, err := readWorkspaceFile(root, file); err == nil {
			t.Errorf("unexpected preview of %q", file)
		}
	}
	if _, err := listWorkspaceDirectory(root, "escape"); err == nil {
		t.Error("symlink directory was browsed")
	}
	original, err := os.ReadFile(filepath.Join(root, "src", "main.go"))
	if err != nil || string(original) != "package main\n" {
		t.Fatalf("source changed: %q, %v", original, err)
	}
}

func TestWorkspaceImagePreview(t *testing.T) {
	root := t.TempDir()
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+9f1kAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pixel.png"), png, 0600); err != nil {
		t.Fatal(err)
	}
	file, err := readWorkspaceFile(root, "pixel.png")
	if err != nil || file.ImageMIME != "image/png" || file.ImageBase64 != base64.StdEncoding.EncodeToString(png) || file.Content != "" || file.Size != int64(len(png)) {
		t.Fatalf("bad PNG preview: %+v, %v", file, err)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"/>`
	for name, data := range map[string][]byte{"icon.svg": []byte(svg), "fake.png": []byte("<script>alert(1)</script>"), "large.png": make([]byte, maxWorkspaceImageBytes+1)} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	file, err = readWorkspaceFile(root, "icon.svg")
	if err != nil || file.ImageMIME != "image/svg+xml" || file.Content != svg {
		t.Fatalf("bad SVG: %+v %v", file, err)
	}
	file, err = readWorkspaceFile(root, "fake.png")
	if err != nil || file.ImageMIME != "" {
		t.Fatalf("mislabeled HTML was treated as image: %+v %v", file, err)
	}
	if _, err := readWorkspaceFile(root, "large.png"); err != errWorkspaceImageTooLarge {
		t.Fatalf("size limit: %v", err)
	}
	if _, err := readWorkspaceFile(root, "../pixel.png"); err == nil {
		t.Fatal("accepted traversal")
	}
}
