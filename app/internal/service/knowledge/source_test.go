package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportJSONAndRead(t *testing.T) {
	// Unique fixture avoids collisions with other local knowledge sources.
	source := NewSource(t.TempDir(), nil)
	input := `{"schemaVersion":1,"id":"unit-test-inline-pack","version":"1","status":"draft","entries":[{"id":"unit-test-skill","title":"Unit skill","path":"skills/unit/SKILL.md","kind":"skills","load":"on-demand","status":"draft","content":"# Unit skill"}]}`
	pack, err := source.ImportJSON(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if pack.Ref != "inline-json" || pack.ID != "unit-test-inline-pack" || pack.Entries[0].Bytes == 0 {
		t.Fatalf("unexpected pack: %+v", pack)
	}
	document, err := ReadEntry(context.Background(), pack.Root, "unit-test-skill")
	if err != nil || document != "# Unit skill" {
		t.Fatalf("document=%q err=%v", document, err)
	}
	if _, err := os.Stat(filepath.Join(pack.Root, "skills", "unit", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	missing := strings.Replace(input, `"content":"# Unit skill"`, `"description":"Missing document content"`, 1)
	if _, err := source.ImportJSON(context.Background(), missing); err == nil {
		t.Error("accepted manifest without document content")
	}
	traversal := strings.Replace(input, "skills/unit/SKILL.md", "../outside.md", 1)
	if _, err := source.ImportJSON(context.Background(), traversal); err == nil {
		t.Error("accepted traversal path")
	}
}

func TestLoadLocalGenericManifest(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Test"), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := `{"schemaVersion":1,"id":"custom-pack","version":"1","entries":[{"id":"readme","path":"README.md","kind":"references","load":"on-demand","status":"approved"}]}`
	if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := LoadLocal(context.Background(), root)
	if err != nil || p.ID != "custom-pack" || p.Entries[0].Bytes != 6 {
		t.Fatalf("pack=%+v err=%v", p, err)
	}
}

func TestLoadLocalRequiresManifestApplicabilityMetadata(t *testing.T) {
	tests := []struct {
		name    string
		entries string
	}{
		{
			name:    "missing load",
			entries: `[{"id":"readme","path":"README.md","kind":"references","status":"approved"}]`,
		},
		{
			name:    "missing status",
			entries: `[{"id":"readme","path":"README.md","kind":"references","load":"on-demand"}]`,
		},
		{
			name:    "duplicate path",
			entries: `[{"id":"one","path":"README.md","kind":"references","load":"on-demand","status":"approved"},{"id":"two","path":"README.md","kind":"references","load":"on-demand","status":"draft"}]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("# Test"), 0600); err != nil {
				t.Fatal(err)
			}
			manifest := `{"schemaVersion":1,"id":"custom-pack","version":"1","entries":` + test.entries + `}`
			if err := os.WriteFile(filepath.Join(root, "manifest.json"), []byte(manifest), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadLocal(context.Background(), root); err == nil {
				t.Fatal("accepted invalid manifest metadata")
			}
		})
	}
}
