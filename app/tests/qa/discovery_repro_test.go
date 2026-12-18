//go:build qarepro

package qa_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-005: a separate repository nested inside another checkout (not a
// submodule) and a symlinked repository are not discovered.
func TestQA005NestedAndSymlinkedRepositoriesAreDiscovered(t *testing.T) {
	root := t.TempDir()
	execfixture.InitRepository(t, filepath.Join(root, "platform"), map[string]string{".gitignore": "services/\n"})
	execfixture.InitRepository(t, filepath.Join(root, "platform", "services", "billing"), map[string]string{"README.md": "billing\n"})
	elsewhere := t.TempDir()
	execfixture.InitRepository(t, filepath.Join(elsewhere, "shared"), map[string]string{"README.md": "shared\n"})
	if err := os.Symlink(filepath.Join(elsewhere, "shared"), filepath.Join(root, "shared")); err != nil {
		t.Fatal(err)
	}

	scanned, err := console(t).ScanProjectFolder(root)
	found := scanned.Repositories
	if err != nil {
		t.Fatal(err)
	}
	base := resolved(t, root)
	for _, want := range []string{
		filepath.Join(base, "platform", "services", "billing"),
		resolved(t, filepath.Join(elsewhere, "shared")),
	} {
		if !slices.Contains(found, want) {
			t.Errorf("%s not discovered: %v", want, found)
		}
	}
}
