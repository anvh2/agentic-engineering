package knowledge

type Kind string

const (
	KindDocument Kind = "DOCUMENT"
	KindDraft    Kind = "DRAFT"
)

type Source struct {
	Root       string `json:"root"`
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
	Manifest   string `json:"manifest"`
}
