package document

import (
	"bytes"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

var (
	pngMagic  = []byte("\x89PNG\r\n\x1a\n")
	jpegMagic = []byte("\xff\xd8\xff")
)

// ImageMime names the type of an image by its first bytes, never by a file
// name or a claimed type; it is empty for anything but PNG and JPEG.
func ImageMime(data []byte) string {
	switch {
	case bytes.HasPrefix(data, pngMagic):
		return "image/png"
	case bytes.HasPrefix(data, jpegMagic):
		return "image/jpeg"
	}
	return ""
}

// Evidence is one record as read, with its key and the repository name. A
// list leaves Image empty; reading one record fills it.
type Evidence struct {
	models.Evidence
	Key        string `json:"key"`
	Plan       string `json:"plan"`
	Repository string `json:"repository,omitempty"`
	HasImage   bool   `json:"has_image,omitempty"`
}

// EvidenceFilter narrows a plan's evidence. Repository is a name; every
// field is optional.
type EvidenceFilter struct {
	Commit     string
	Repository string
	Kind       models.EvidenceKind
}

// AddEvidence is a new record. RecordedBy and Role come from the
// authenticated agent, or are Antra's own for a CI read; a caller never takes
// them from a request.
type AddEvidence struct {
	PlanID     int64
	Kind       models.EvidenceKind
	Provenance models.EvidenceProvenance
	RecordedBy string
	Role       string
	// Repository names a project repository; empty only for a NOTE.
	Repository string
	CommitSHA  string
	Dirty      bool
	Summary    string
	Detail     models.EvidenceDetail
	Output     string
	Image      []byte
}

// EvidenceRecord is AddEvidence after the service validated it and resolved
// the project and the repository, ready for the store.
type EvidenceRecord struct {
	AddEvidence
	ProjectID    int64
	RepositoryID int64
	ImageMime    string
	ImageSHA256  string
}
