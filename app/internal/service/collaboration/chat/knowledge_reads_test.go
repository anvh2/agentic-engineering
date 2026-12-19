package chat

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

func TestObservedKnowledgeReadsListEachDocumentOnceInReadOrder(t *testing.T) {
	dir := t.TempDir()
	if got := observedKnowledgeReads(dir); got != nil {
		t.Fatalf("no note is no evidence of a read: %v", got)
	}
	note := "dna\n\nstandards.security\ndna\n  role.developer  \n"
	if err := os.WriteFile(filepath.Join(dir, knowledgeapi.ReadsFile), []byte(note), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := observedKnowledgeReads(dir), []string{"dna", "standards.security", "role.developer"}; !slices.Equal(got, want) {
		t.Fatalf("reads = %v, want %v", got, want)
	}
}

func TestObservedKnowledgeReadsAreBounded(t *testing.T) {
	dir := t.TempDir()
	note := strings.Repeat("x", maxReadsBytes*2) + "\nlate\n"
	if err := os.WriteFile(filepath.Join(dir, knowledgeapi.ReadsFile), []byte(note), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range observedKnowledgeReads(dir) {
		if id == "late" || len(id) > 256 {
			t.Fatalf("an oversized note must not yield %q", id[:min(len(id), 20)])
		}
	}
}
