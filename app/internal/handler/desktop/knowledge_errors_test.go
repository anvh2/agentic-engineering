package desktop

import (
	"errors"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/github"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

// D-11: a knowledge failure the Director can correct is reported as the
// specific catalog error, not the generic one. Nothing here reaches the network.
func TestKnowledgeErrorsSayWhatToCorrect(t *testing.T) {
	session := &Session{}
	session.Set(t.Context())
	cache := t.TempDir()
	source := NewKnowledgeSource(session, knowledge.NewSource(cache, github.New(cache, time.Second, time.Second)), logr.Discard())

	if _, err := source.ImportJSON("{not json"); !errors.Is(err, erp.KnowledgeInvalidJSON) {
		t.Fatalf("invalid JSON: %v", err)
	}
	if _, err := source.ImportJSON(`{"schemaVersion":2,"id":"x","entries":[]}`); !errors.Is(err, erp.KnowledgeInvalidManifest) {
		t.Fatalf("unsupported manifest: %v", err)
	}
	for _, url := range []string{"http://github.com/o/r", "https://gitlab.com/o/r", "https://github.com/only-owner", "https://github.com/o/r/blob/main/x"} {
		if _, err := source.SyncRepository(url, "", ""); !errors.Is(err, erp.KnowledgeInvalidURL) {
			t.Fatalf("%s: %v", url, err)
		}
		if _, err := source.ListGitRefs(url); !errors.Is(err, erp.KnowledgeInvalidURL) {
			t.Fatalf("refs %s: %v", url, err)
		}
	}
	if _, err := source.SyncRepository("https://github.com/o/r/tree/bad..ref", "", ""); !errors.Is(err, erp.KnowledgeInvalidRef) {
		t.Fatalf("invalid ref: %v", err)
	}
	if _, err := source.LoadLocal(t.TempDir()); err == nil || errors.Is(err, erp.Internal) {
		t.Fatalf("missing local manifest: %v", err)
	}
}
