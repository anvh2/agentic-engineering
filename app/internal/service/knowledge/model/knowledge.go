// Package knowledge holds the persisted state of the knowledge module.
package knowledge

// Kind is the stage of a global document.
type Kind string

const (
	// KindDocument is published knowledge that agents are given.
	KindDocument Kind = "DOCUMENT"
	// KindDraft awaits the Director's approval.
	KindDraft Kind = "DRAFT"
)

// Source is the knowledge pack the Director selected, the one SOURCE row of
// the knowledge table. The zero value means none is selected.
type Source struct {
	Root       string `json:"root"`
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
	Manifest   string `json:"manifest"`
}
