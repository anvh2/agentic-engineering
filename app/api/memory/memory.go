// Package memory is the contract of Project Memory: what a project already
// decided, drafted and finished, searched by section and read by reference
// (ADR-028). It is one project's; Engineering Knowledge is every project's.
package memory

import (
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/markdown"
)

// TypeOutcome is the type of an outcome, beside those of documents.
const TypeOutcome models.DocumentType = "OUTCOME"

const (
	// DefaultHits and MaxHits bound the results of one search.
	DefaultHits = 10
	MaxHits     = 50
	// MaxOutcomes bounds the outcomes among them, so what agents reported
	// never outweighs what the Owner approved.
	MaxOutcomes = 3
	// MaxQueryBytes bounds the searched text.
	MaxQueryBytes = 1024
)

// Status is the authority of a text. It is derived when asked and never
// written in the text itself.
type Status string

const (
	// StatusApproved is the approved revision of a document.
	StatusApproved Status = "approved"
	// StatusDraft is a revision the Owner has not approved.
	StatusDraft Status = "draft"
	// StatusSuperseded is a document another approved document replaced.
	StatusSuperseded Status = "superseded"
	// StatusHistorical is a revision older than the approved one, or than the
	// latest draft.
	StatusHistorical Status = "historical"
	// StatusOutcome is what agents reported for an accepted issue; it is
	// never a decision.
	StatusOutcome Status = "outcome"
)

// Search asks for sections of one project. Drafts and Superseded add those
// groups; without them only their number is returned.
type Search struct {
	ProjectID  int64
	Text       string
	Type       models.DocumentType
	Limit      int
	Drafts     bool
	Superseded bool
}

// Hit is a section that matched. Ref reads it.
type Hit struct {
	Ref     string `json:"ref"`
	Status  Status `json:"status"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Heading string `json:"heading,omitempty"`
	Bytes   int    `json:"bytes"`
	Snippet string `json:"snippet"`
}

// Matches counts the sections that matched, returned or not.
type Matches struct {
	Approved   int `json:"approved"`
	Outcomes   int `json:"outcomes"`
	Drafts     int `json:"drafts"`
	Superseded int `json:"superseded"`
}

// Found is the result of a search, best match first in each group. The
// groups are ranked separately, so a draft or an outcome never displaces an
// approved document.
type Found struct {
	Approved   []Hit `json:"approved"`
	Outcomes   []Hit `json:"outcomes"`
	Drafts     []Hit `json:"drafts,omitempty"`
	Superseded []Hit `json:"superseded,omitempty"`
	// AnyWord says that nothing held every word, so these hold some of them.
	AnyWord bool    `json:"any_word,omitempty"`
	Matches Matches `json:"matches"`
}

// Read asks for a text by reference: KEY for a document or an issue's
// outcome, KEY@rN for a revision, KEY@xN for the outcome of an execution,
// each with an optional #S for one section.
type Read struct {
	ProjectID int64
	Ref       string
	// Section is the section number; it overrides the one in Ref.
	Section int
	// Latest makes a key alone mean the latest revision instead of the
	// approved one.
	Latest bool
	// Outline returns the sections instead of the text.
	Outline bool
	// Offset and Limit return part of the text, in bytes; no limit returns
	// the rest.
	Offset int
	Limit  int
}

// Text is a text or a part of it. Content is data the project holds; its
// authority is Status, never what it says about itself.
type Text struct {
	Ref     string `json:"ref"`
	Status  Status `json:"status"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Heading string `json:"heading,omitempty"`
	Content string `json:"content"`
	// Offset is where Content starts and Bytes the size of the whole text.
	// Next is the offset of the rest; zero when Content reaches the end.
	Offset int `json:"offset,omitempty"`
	Bytes  int `json:"bytes"`
	Next   int `json:"next,omitempty"`
	// Digest is the SHA-256 of the whole text referred to. A manifest keeps
	// it; a reader has no use for it, so it costs no context.
	Digest string `json:"-"`
	// Approved and Latest are the document's approved and latest revision
	// when they are not the one returned.
	Approved int64 `json:"approved_revision,omitempty"`
	Latest   int64 `json:"latest_revision,omitempty"`
	// SupersededBy is the approved document that replaced this one.
	SupersededBy string `json:"superseded_by,omitempty"`
	// Redacted says that secrets were taken out of the text.
	Redacted bool      `json:"redacted,omitempty"`
	Outline  []Section `json:"outline,omitempty"`
}

// Section is one entry of an outline.
type Section struct {
	Number  int    `json:"number"`
	Heading string `json:"heading"`
	Bytes   int    `json:"bytes"`
}

// Match is a section the index found, with its stored text.
type Match struct {
	Status      Status
	Key         string
	Type        models.DocumentType
	Title       string
	Heading     string
	Body        string
	Revision    int64
	ExecutionID int64
	Number      int
	Bytes       int
}

// Matched is what the index found.
type Matched struct {
	Matches []Match
	AnyWord bool
	Total   Matches
}

// Source is one revision of a document or one outcome, whole.
type Source struct {
	Status       Status
	Key          string
	Type         models.DocumentType
	Title        string
	Content      string
	Sections     []markdown.Section
	Revision     int64
	ExecutionID  int64
	Approved     int64
	Latest       int64
	SupersededBy string
}

// SourceRef names a source of a project. Revision or ExecutionID is zero
// when the reference names none; Latest then chooses the latest revision
// over the approved one.
type SourceRef struct {
	ProjectID   int64
	Key         string
	Revision    int64
	ExecutionID int64
	Latest      bool
}
