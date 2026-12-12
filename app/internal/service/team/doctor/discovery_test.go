package doctor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverSkills(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	for _, root := range []string{
		filepath.Join(home, ".claude", "skills", "global-skill"),
		filepath.Join(project, ".claude", "skills", "local-skill"),
	} {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("# Skill"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result := DiscoverSkills(home, project, "Claude")
	if len(result.Skills) != 2 {
		t.Fatalf("expected two candidates, got %+v", result)
	}
	scopes := map[string]string{}
	for _, skill := range result.Skills {
		scopes[skill.Name] = skill.Scope
	}
	if scopes["global-skill"] != "Global" || scopes["local-skill"] != "Local" {
		t.Fatalf("incorrect scopes: %v", scopes)
	}
	if len(result.Warnings) == 0 {
		t.Fatal("partial inventory must report limitations")
	}
	if got := DiscoverSkills(home, project, "Codex"); len(got.Skills) != 0 {
		t.Fatalf("cross-harness discovery: %+v", got)
	}
}

func TestDirectoryCheck(t *testing.T) {
	root := t.TempDir()
	if got := directoryCheck("Storage", root); got.State != "Detected" {
		t.Fatalf("existing directory: %+v", got)
	}
	missing := filepath.Join(root, "missing")
	if got := directoryCheck("Storage", missing); got.State != "Not created" {
		t.Fatalf("missing directory: %+v", got)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("diagnostic must not create directories")
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got := directoryCheck("Storage", file); got.State != "Invalid" {
		t.Fatalf("file instead of directory: %+v", got)
	}
}
