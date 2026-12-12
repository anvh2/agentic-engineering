package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestSavingAProjectRefusesAnUnusableNewRepositoryPath(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	ctx := context.Background()
	stored := func() []projectmodel.Project {
		t.Helper()
		projects, err := f.Service.Projects(ctx, nil)
		if err != nil || len(projects) == 0 {
			t.Fatalf("projects = %+v, %v", projects, err)
		}
		return projects
	}
	before := stored()
	adding := func(path string) []projectmodel.Project {
		changed := stored()
		changed[0].Repositories = append(slices.Clone(changed[0].Repositories), projectmodel.Repository{ID: "added", Name: "added", Path: path})
		return changed
	}

	plain := t.TempDir()
	file := filepath.Join(plain, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"nonexistent": filepath.Join(plain, "missing"), "plain directory": plain, "file": file, "relative": "relative/path",
	} {
		if _, err := f.Service.Projects(ctx, adding(path)); !errors.Is(err, erp.RepositoryPathInvalid) {
			t.Fatalf("%s path: %v", name, err)
		}
		if got := stored(); len(got[0].Repositories) != len(before[0].Repositories) {
			t.Fatalf("%s path was saved: %+v", name, got[0].Repositories)
		}
	}

	added := t.TempDir()
	execfixture.Git(t, added, "init", "-q")
	saved, err := f.Service.Projects(ctx, adding(added))
	if err != nil || len(saved[0].Repositories) != len(before[0].Repositories)+1 {
		t.Fatalf("a Git root: %+v, %v", saved, err)
	}

	// A stored checkout that has since disappeared does not block later saves.
	if err := os.RemoveAll(added); err != nil {
		t.Fatal(err)
	}
	renamed := stored()
	renamed[0].Name = "Renamed"
	saved, err = f.Service.Projects(ctx, renamed)
	if err != nil || saved[0].Name != "Renamed" {
		t.Fatalf("save beside a missing stored checkout: %v", err)
	}
}
