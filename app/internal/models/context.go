package models

import (
	"fmt"
	"time"
)

const (
	// ContextManifestVersion is the only format of a manifest so far.
	ContextManifestVersion = 1
	// MaxContextEntries bounds a manifest, whose entries every session of the
	// issue is shown.
	MaxContextEntries = 30
	// MaxContextReasonBytes bounds why an entry is listed.
	MaxContextReasonBytes = 200
)

type ContextKind string

const (
	ContextKindDocument ContextKind = "document"
	ContextKindOutcome  ContextKind = "outcome"
	ContextKindCode     ContextKind = "code"
)

// ContextManifest lists the context an issue starts from. It holds
// references and never their text (ADR-028).
type ContextManifest struct {
	Version int            `json:"version"`
	Entries []ContextEntry `json:"entries"`
}

// ContextEntry names one text for good: a revision of a document, the outcome
// of one execution, or a file at one commit.
type ContextEntry struct {
	Kind ContextKind `json:"kind"`
	// Ref is KEY@r<revision>, KEY@x<execution> or repository@commit:path.
	Ref string `json:"ref"`
	// Section is the section of a document or outcome; zero is all of it.
	Section int `json:"section,omitempty"`
	// Digest is the SHA-256 of the text referred to and Status what the text
	// was when it was listed. Antra fills both; code has neither.
	Digest   string `json:"digest,omitempty"`
	Status   string `json:"status,omitempty"`
	Reason   string `json:"reason"`
	Required bool   `json:"required"`
}

// TurnContext is what one turn asked Project Memory for. It holds references,
// sizes and times, never text or search words.
type TurnContext struct {
	Calls []ContextCall `json:"calls,omitempty"`
	// Omitted counts the calls after the recorded ones.
	Omitted int `json:"omitted,omitempty"`
	// Bytes is what both tools returned in the turn and Budget its limit.
	Bytes  int `json:"bytes"`
	Budget int `json:"budget"`
}

type ContextAction string

const (
	ContextActionSearch ContextAction = "search"
	ContextActionRead   ContextAction = "read"
)

// ContextCall is one search or read.
type ContextCall struct {
	Action     ContextAction `json:"action"`
	At         time.Time     `json:"at"`
	DurationUS int64         `json:"duration_us"`
	// Bytes is the size of the answer.
	Bytes int `json:"bytes"`
	// Note says why an answer holds no text: refused_budget, repeated,
	// not_found or failed.
	Note string `json:"note,omitempty"`
	// Items are the sections a search returned or the text a read loaded.
	Items []ContextItem `json:"items,omitempty"`
}

// ContextItem is one text of a call. A search discovered it. A read
// retrieved it, and supplied the part that Supplied counts.
type ContextItem struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
	// Bytes is the size of the whole text.
	Bytes    int `json:"bytes"`
	Offset   int `json:"offset,omitempty"`
	Supplied int `json:"supplied,omitempty"`
}

// ContextState is one thing a trace says about a text of a call. Action and
// LoadPolicy are the tracer's words.
type ContextState struct {
	Action     string
	LoadPolicy string
	Bytes      int
	Reason     string
}

// States maps the text to the tracer's actions. A search discovers a text
// (SELECTED). A read retrieves it (RETRIEVED) and supplies what it returned
// (INJECTED), which can be a part of it or nothing. None of them says that
// the model used the text.
func (i ContextItem) States(action ContextAction) []ContextState {
	if action == ContextActionSearch {
		return []ContextState{{Action: "SELECTED", LoadPolicy: "DISCOVERY", Bytes: i.Bytes, Reason: i.Status + ": returned by a search"}}
	}
	states := []ContextState{{Action: "RETRIEVED", LoadPolicy: "ON_DEMAND", Bytes: i.Bytes, Reason: i.Status + ": loaded for a read"}}
	if i.Supplied == 0 {
		return states
	}
	reason := i.Status + ": returned to the turn"
	if i.Supplied < i.Bytes {
		reason = fmt.Sprintf("%s: bytes %d to %d of %d returned to the turn", i.Status, i.Offset, i.Offset+i.Supplied, i.Bytes)
	}
	return append(states, ContextState{Action: "INJECTED", LoadPolicy: "ON_DEMAND", Bytes: i.Supplied, Reason: reason})
}
