package memory

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/markdown"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type fakeStore struct {
	matched api.Matched
	source  api.Source
	err     error
	search  api.Search
	ref     api.SourceRef
	project projectapi.Project
}

func (f *fakeStore) SearchMemory(_ context.Context, search api.Search) (api.Matched, error) {
	f.search = search
	return f.matched, f.err
}

func (f *fakeStore) MemorySource(_ context.Context, ref api.SourceRef) (api.Source, error) {
	f.ref = ref
	return f.source, f.err
}

func (f *fakeStore) Project(context.Context, int64) (projectapi.Project, error) {
	return f.project, f.err
}

func document(content string) api.Source {
	return api.Source{
		Status:   api.StatusApproved,
		Key:      "AEP-DOC-1",
		Type:     models.DocumentTypeGeneral,
		Title:    "Notes",
		Content:  content,
		Sections: markdown.Sections(content),
		Revision: 2,
		Approved: 2,
		Latest:   3,
	}
}

func token() string { return "gh" + "p_" + strings.Repeat("Z", 40) }

func TestSearchGroupsHitsByAuthorityAndHidesSecrets(t *testing.T) {
	db := &fakeStore{matched: api.Matched{
		AnyWord: true,
		Total:   api.Matches{Approved: 1, Outcomes: 1, Drafts: 4},
		Matches: []api.Match{
			{
				Status:   api.StatusApproved,
				Key:      "AEP-DOC-1",
				Type:     models.DocumentTypeGeneral,
				Title:    "Notes",
				Heading:  "Limits " + token(),
				Body:     strings.Repeat("x ", 80) + token() + " limit",
				Revision: 2,
				Number:   4,
				Bytes:    210,
			},
			{
				Status:      api.StatusOutcome,
				Key:         "AEP-12",
				Type:        api.TypeOutcome,
				Body:        "limit",
				ExecutionID: 83,
				Number:      2,
			},
		},
	}}
	found, err := New(db, logr.Discard()).Search(context.Background(), api.Search{ProjectID: 1, Text: " limit "})
	if err != nil {
		t.Fatal(err)
	}
	if db.search.Limit != api.DefaultHits || db.search.Text != "limit" || !found.AnyWord || found.Matches.Drafts != 4 || found.Drafts != nil {
		t.Fatalf("search = %+v, found = %+v", db.search, found)
	}
	hit := found.Approved[0]
	if hit.Ref != "AEP-DOC-1@r2#4" || hit.Type != "general" || hit.Bytes != 210 || !strings.Contains(hit.Snippet, "limit") {
		t.Fatalf("hit = %+v", hit)
	}
	if strings.Contains(hit.Snippet+hit.Heading, "ZZZ") {
		t.Fatalf("a secret was shown: %+v", hit)
	}
	if found.Outcomes[0].Ref != "AEP-12@x83#2" || found.Outcomes[0].Type != "outcome" {
		t.Fatalf("outcome = %+v", found.Outcomes[0])
	}
}

func TestSearchRefusesWhatItCannotAnswer(t *testing.T) {
	db := &fakeStore{}
	for name, search := range map[string]api.Search{
		"empty":     {Text: "  "},
		"too long":  {Text: strings.Repeat("a", api.MaxQueryBytes+1)},
		"not UTF-8": {Text: "\xff"},
		"type":      {Text: "a", Type: "NOTE"},
		"limit":     {Text: "a", Limit: api.MaxHits + 1},
	} {
		if _, err := New(db, logr.Discard()).Search(context.Background(), search); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("%s = %v", name, err)
		}
	}
	db.err = errors.New("disk")
	if _, err := New(db, logr.Discard()).Search(context.Background(), api.Search{Text: "a"}); !errors.Is(err, erp.Internal) {
		t.Errorf("store failure = %v", err)
	}
}

func TestReadReturnsPartsThatJoinToTheText(t *testing.T) {
	content := "# Notes\n\nĐóng gói dữ liệu.\n\n## Limits\n\nEight."
	service := New(&fakeStore{source: document(content)}, logr.Discard())
	whole, err := service.Read(context.Background(), api.Read{ProjectID: 1, Ref: "AEP-DOC-1"})
	if err != nil || whole.Content != content || whole.Ref != "AEP-DOC-1@r2" || whole.Next != 0 || whole.Latest != 3 {
		t.Fatalf("whole = %+v, %v", whole, err)
	}
	var joined strings.Builder
	for offset := 0; ; {
		part, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1", Offset: offset, Limit: 5})
		if err != nil || len(part.Content) == 0 || len(part.Content) > 5 || part.Digest != whole.Digest || part.Bytes != len(content) {
			t.Fatalf("part at %d = %+v, %v", offset, part, err)
		}
		joined.WriteString(part.Content)
		if part.Next == 0 {
			break
		}
		offset = part.Next
	}
	if joined.String() != content {
		t.Fatalf("joined = %q", joined.String())
	}
	past, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1", Offset: 9000, Limit: 5})
	if err != nil || past.Content != "" || past.Next != 0 {
		t.Fatalf("past the end = %+v, %v", past, err)
	}
}

func TestReadOneSectionOrTheOutline(t *testing.T) {
	db := &fakeStore{source: document("# Notes\n\n## Limits\n\nEight. " + token())}
	service := New(db, logr.Discard())
	section, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1@r2#2"})
	if err != nil || section.Heading != "Limits" || section.Ref != "AEP-DOC-1@r2#2" || !section.Redacted || section.Content != "## Limits\n\nEight. [REDACTED]" {
		t.Fatalf("section = %+v, %v", section, err)
	}
	if db.ref.Revision != 2 || db.ref.Key != "AEP-DOC-1" {
		t.Fatalf("ref = %+v", db.ref)
	}
	outline, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1", Outline: true})
	if err != nil || len(outline.Outline) != 2 || outline.Outline[1].Heading != "Limits" || outline.Content != "" {
		t.Fatalf("outline = %+v, %v", outline, err)
	}
	if _, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1", Section: 3}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("a missing section = %v", err)
	}
}

func TestReadRefusals(t *testing.T) {
	db := &fakeStore{source: document("x")}
	service := New(db, logr.Discard())
	for _, ref := range []string{"", "@r1", "AEP-1@", "AEP-1@2", "AEP-1@r0", "AEP-1@x-1", "AEP-1#0", "AEP-1#a", "AEP-1#99999999999", strings.Repeat("A", 65)} {
		if _, err := service.Read(context.Background(), api.Read{Ref: ref}); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("%q = %v", ref, err)
		}
	}
	db.source = api.Source{Key: "AEP-DOC-1", Latest: 4}
	if _, err := service.Read(context.Background(), api.Read{Ref: "AEP-DOC-1"}); !errors.Is(err, erp.Conflict) || !strings.Contains(err.Error(), "AEP-DOC-1@r4") {
		t.Errorf("a draft alone = %v", err)
	}
	db.err = store.ErrMissing
	if _, err := service.Read(context.Background(), api.Read{Ref: "WEB-DOC-1"}); !errors.Is(err, erp.NotFound) {
		t.Errorf("missing = %v", err)
	}
}
