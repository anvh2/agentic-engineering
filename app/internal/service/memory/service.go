// Package memory answers questions about what a project already decided,
// drafted and finished (ADR-028). The CLI and the MCP tools ask the same
// service, so they give the same answer.
package memory

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/markdown"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Service interface {
	// Search finds sections of one project, approved ones first.
	Search(ctx context.Context, search api.Search) (api.Found, error)
	// Read returns the text a reference names, or a part of it.
	Read(ctx context.Context, read api.Read) (api.Text, error)
	// Resolve checks a context manifest and pins its entries.
	Resolve(ctx context.Context, projectID int64, manifest models.ContextManifest) (models.ContextManifest, error)
	// Refresh updates the statuses of a stored manifest.
	Refresh(ctx context.Context, projectID int64, manifest models.ContextManifest) models.ContextManifest
}

type Store interface {
	SearchMemory(ctx context.Context, search api.Search) (api.Matched, error)
	MemorySource(ctx context.Context, ref api.SourceRef) (api.Source, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
}

type service struct {
	store Store
	log   logr.Logger
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log.WithName("memory")}
}

func (s *service) Search(ctx context.Context, search api.Search) (api.Found, error) {
	logger := s.log.WithName("Service.Search").WithValues("project_id", search.ProjectID)
	search.Text = strings.TrimSpace(search.Text)
	if search.Text == "" || len(search.Text) > api.MaxQueryBytes || !utf8.ValidString(search.Text) {
		return api.Found{}, erp.Invalidf("the search text is 1 to %d bytes of UTF-8", api.MaxQueryBytes)
	}
	if search.Type != "" && search.Type != api.TypeOutcome && !slices.Contains(models.DocumentTypes, search.Type) {
		return api.Found{}, erp.Invalidf("unknown document type %q", search.Type)
	}
	if search.Limit < 0 || search.Limit > api.MaxHits {
		return api.Found{}, erp.Invalidf("a search returns 1 to %d results", api.MaxHits)
	}
	search.Limit = cmp.Or(search.Limit, api.DefaultHits)
	matched, err := s.store.SearchMemory(ctx, search)
	if err != nil {
		logger.Error(err, "Store.SearchMemory")
		return api.Found{}, erp.Internal
	}
	found := api.Found{Approved: []api.Hit{}, Outcomes: []api.Hit{}, AnyWord: matched.AnyWord, Matches: matched.Total}
	groups := map[api.Status]*[]api.Hit{
		api.StatusApproved:   &found.Approved,
		api.StatusOutcome:    &found.Outcomes,
		api.StatusReviewed:   &found.Outcomes,
		api.StatusDraft:      &found.Drafts,
		api.StatusSuperseded: &found.Superseded,
	}
	words := strings.Fields(search.Text)
	for _, match := range matched.Matches {
		group := groups[match.Status]
		*group = append(*group, hit(match, words))
	}
	return found, nil
}

func hit(match api.Match, words []string) api.Hit {
	// Secrets go before the text is cut: half a token no longer looks like one.
	return api.Hit{
		Ref:     sectionRef(sourceRef(match.Key, match.Revision, match.ExecutionID), match.Number),
		Status:  match.Status,
		Type:    strings.ToLower(string(match.Type)),
		Title:   label(match.Title),
		Heading: headingUnder(match.Title, match.Heading),
		Bytes:   match.Bytes,
		Snippet: markdown.Snippet(agent.Redact(match.Body, ""), words...),
	}
}

// headingUnder is a heading path without the title of its document, which
// most documents repeat as their first heading.
func headingUnder(title, path string) string {
	return label(strings.TrimPrefix(path, title+" > "))
}

// maxLabelBytes bounds a title or heading path, which a document can make as
// long as it likes.
const maxLabelBytes = 240

func label(text string) string {
	text = agent.Redact(text, "")
	if len(text) <= maxLabelBytes {
		return text
	}
	return text[:boundary(text, maxLabelBytes)] + "…"
}

func (s *service) Read(ctx context.Context, read api.Read) (api.Text, error) {
	logger := s.log.WithName("Service.Read").WithValues("project_id", read.ProjectID)
	ref, section, ok := parseRef(read.Ref)
	if !ok || read.Section < 0 || read.Offset < 0 || read.Limit < 0 {
		return api.Text{}, erp.Invalidf("a reference is KEY, KEY@r<revision> or KEY@x<execution>, with #<section> for one section")
	}
	ref.ProjectID, ref.Reader, ref.Latest = read.ProjectID, read.Reader, read.Latest
	section = cmp.Or(read.Section, section)
	source, err := s.store.MemorySource(ctx, ref)
	if errors.Is(err, store.ErrMissing) {
		return api.Text{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.MemorySource")
		return api.Text{}, erp.Internal
	}
	if source.Revision == 0 && source.ExecutionID == 0 {
		return api.Text{}, erp.Conflictf("%s has no approved revision; read the draft as %s if you mean it", source.Key, sourceRef(source.Key, source.Latest, 0))
	}
	text := api.Text{
		Ref:          sourceRef(source.Key, source.Revision, source.ExecutionID),
		Status:       source.Status,
		Type:         strings.ToLower(string(source.Type)),
		Title:        label(source.Title),
		SupersededBy: source.SupersededBy,
	}
	if source.Approved != source.Revision {
		text.Approved = source.Approved
	}
	if source.Latest != source.Revision {
		text.Latest = source.Latest
	}
	if read.Outline {
		text.Bytes, text.Digest = len(source.Content), digest(source.Content)
		for _, section := range source.Sections {
			text.Outline = append(text.Outline, api.Section{
				Number:  section.Number,
				Heading: headingUnder(source.Title, section.Path),
				Bytes:   section.End - section.Start,
			})
		}
		return text, nil
	}
	content := source.Content
	if section > len(source.Sections) {
		return api.Text{}, erp.Invalidf("%s has %d sections", text.Ref, len(source.Sections))
	}
	if section > 0 {
		part := source.Sections[section-1]
		content = content[part.Start:part.End]
		text.Ref, text.Heading = sectionRef(text.Ref, section), headingUnder(source.Title, part.Path)
	}
	text.Digest = digest(content)
	// The offsets are those of the text without its secrets, which is the
	// only one the reader sees.
	clean := agent.Redact(content, "")
	text.Redacted, text.Bytes = clean != content, len(clean)
	text.Offset = boundary(clean, read.Offset)
	end := len(clean)
	if read.Limit > 0 {
		end = boundary(clean, text.Offset+read.Limit)
	}
	text.Content = clean[text.Offset:end]
	if end < len(clean) {
		text.Next = end
	}
	return text, nil
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// boundary moves a byte offset back to the start of its character and inside
// the text.
func boundary(text string, offset int) int {
	if offset >= len(text) {
		return len(text)
	}
	for offset > 0 && !utf8.RuneStart(text[offset]) {
		offset--
	}
	return offset
}

// sourceRef names a revision or an outcome for good: AEP-PLAN-1@r3, AEP-12@x83.
func sourceRef(key string, revision, executionID int64) string {
	if executionID > 0 {
		return fmt.Sprintf("%s@x%d", key, executionID)
	}
	return fmt.Sprintf("%s@r%d", key, revision)
}

func sectionRef(ref string, section int) string {
	return ref + "#" + strconv.Itoa(section)
}

func parseRef(text string) (api.SourceRef, int, bool) {
	var ref api.SourceRef
	text = strings.TrimSpace(text)
	text, number, hasSection := strings.Cut(text, "#")
	section := 0
	if hasSection {
		value, ok := positive(number)
		if !ok || value > int64(^uint32(0)>>1) {
			return ref, 0, false
		}
		section = int(value)
	}
	key, version, hasVersion := strings.Cut(text, "@")
	if key == "" || len(key) > 64 {
		return ref, 0, false
	}
	ref.Key = key
	if !hasVersion {
		return ref, section, true
	}
	revision, isRevision := strings.CutPrefix(version, "r")
	execution, isExecution := strings.CutPrefix(version, "x")
	var ok bool
	if isRevision {
		ref.Revision, ok = positive(revision)
	}
	if isExecution {
		ref.ExecutionID, ok = positive(execution)
	}
	return ref, section, ok
}

func positive(text string) (int64, bool) {
	value, err := strconv.ParseInt(text, 10, 64)
	return value, err == nil && value > 0
}
