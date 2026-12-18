package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
)

func knowledgeDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	index := knowledgeapi.KnowledgeIndex{
		Pack: "engineering-knowledge", Version: "1", Status: "approved", Revision: "0123456789abcdef", Role: "Developer",
		Documents: []knowledgeapi.IndexedDocument{
			{ID: "dna", Title: "DNA", Kind: "engineering", Status: "draft", Required: true, Path: "dna.md"},
			{ID: "go.guide", Title: "Go guide", Kind: "guides", Status: "approved", Description: "Go code", Path: "guides/go.md"},
		},
	}
	raw, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		knowledgeapi.IndexFile: string(raw),
		"dna.md":               "---\nid: dna\n---\n# DNA\nKeep it simple.\n",
		"guides/go.md":         "# Go\nWrap errors.\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runKnowledgeWith(dir string, args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	exit := runKnowledge(args, IO{Stdout: &stdout, Stderr: &stderr, Getenv: func(name string) string {
		if name == envKnowledge {
			return dir
		}
		return ""
	}})
	return exit, stdout.String(), stderr.String()
}

func TestKnowledgeListAndShow(t *testing.T) {
	dir := knowledgeDir(t)
	exit, stdout, _ := runKnowledgeWith(dir, "list")
	if exit != ExitOK || !strings.Contains(stdout, "dna") || !strings.Contains(stdout, "required") || !strings.Contains(stdout, "Go guide") {
		t.Fatalf("list: %d %q", exit, stdout)
	}
	exit, stdout, _ = runKnowledgeWith(dir, "show", "--required")
	if exit != ExitOK || !strings.Contains(stdout, "Keep it simple.") || strings.Contains(stdout, "id: dna") || strings.Contains(stdout, "Wrap errors.") {
		t.Fatalf("show --required: %d %q", exit, stdout)
	}
	exit, stdout, _ = runKnowledgeWith(dir, "show", "go.guide", "--json")
	var documents []knowledgeDocument
	if exit != ExitOK || json.Unmarshal([]byte(stdout), &documents) != nil || len(documents) != 1 || documents[0].Body != "# Go\nWrap errors.\n" {
		t.Fatalf("show --json: %d %q", exit, stdout)
	}
	exit, stdout, _ = runKnowledgeWith(dir, "list", "--json")
	var index knowledgeapi.KnowledgeIndex
	if exit != ExitOK || json.Unmarshal([]byte(stdout), &index) != nil || len(index.Documents) != 2 {
		t.Fatalf("list --json: %d %q", exit, stdout)
	}
}

func TestKnowledgeErrors(t *testing.T) {
	dir := knowledgeDir(t)
	if exit, _, stderr := runKnowledgeWith(dir, "show", "ghost"); exit != ExitCode(CodeNotFound) || !strings.Contains(stderr, "ghost") {
		t.Fatalf("unknown id: %d %q", exit, stderr)
	}
	for _, args := range [][]string{{"show"}, {"show", "dna", "--required"}, {"list", "dna"}, {"list", "--required"}} {
		if exit, _, _ := runKnowledgeWith(dir, args...); exit != ExitUsage {
			t.Fatalf("%v: exit %d, want usage", args, exit)
		}
	}
	if exit, _, _ := runKnowledgeWith(dir, "remove"); exit != ExitUsage {
		t.Fatalf("unknown command: exit %d", exit)
	}
	if exit, _, _ := runKnowledgeWith(dir); exit != ExitUsage {
		t.Fatalf("no command: exit %d", exit)
	}
	if exit, stdout, _ := runKnowledgeWith(dir, "--help"); exit != ExitOK || !strings.Contains(stdout, "show --required") {
		t.Fatalf("help: %d %q", exit, stdout)
	}
	for _, missing := range []string{"", "relative/dir", filepath.Join(dir, "absent")} {
		exit, stdout, _ := runKnowledgeWith(missing, "list", "--json")
		if exit != ExitCode(CodeNotReady) || !strings.Contains(stdout, string(CodeNotReady)) {
			t.Fatalf("dir %q: %d %q", missing, exit, stdout)
		}
	}
}

func TestKnowledgeShowStaysInsideItsDirectory(t *testing.T) {
	dir := knowledgeDir(t)
	outside := filepath.Join(filepath.Dir(dir), "secret.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(knowledgeapi.KnowledgeIndex{Documents: []knowledgeapi.IndexedDocument{{ID: "escape", Path: "../secret.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, knowledgeapi.IndexFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if exit, stdout, _ := runKnowledgeWith(dir, "show", "escape"); exit == ExitOK || strings.Contains(stdout, "secret") {
		t.Fatalf("escape: %d %q", exit, stdout)
	}
}
