package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// Memory searches and reads Project Memory through the same service as the
// MCP tools, so both give an agent the same answer.
type Memory interface {
	Search(ctx context.Context, search memoryapi.Search) (memoryapi.Found, error)
	Read(ctx context.Context, read memoryapi.Read) (memoryapi.Text, error)
	Resolve(ctx context.Context, projectID int64, manifest models.ContextManifest) (models.ContextManifest, error)
}

// MemoryTextResult is the response of documents get for a section, an
// outline or a reference from a search.
type MemoryTextResult struct {
	Text memoryapi.Text `json:"text"`
}

// SearchDocuments finds sections by their words.
func (c *Client) SearchDocuments(ctx context.Context, project, kind, text string, limit int, approvedOnly, all bool) (DocumentListResult, error) {
	query := url.Values{"q": {text}}
	for name, value := range map[string]string{"project": project, "type": kind} {
		if value != "" {
			query.Set(name, value)
		}
	}
	for name, set := range map[string]bool{"approved_only": approvedOnly, "all": all} {
		if set {
			query.Set(name, "true")
		}
	}
	if limit != 0 {
		query.Set("limit", strconv.Itoa(limit))
	}
	var result DocumentListResult
	err := c.do(ctx, http.MethodGet, "/v1/documents", query, nil, &result)
	return result, err
}

// ReadMemory reads a section, an outline or an exact reference.
func (c *Client) ReadMemory(ctx context.Context, ref string, section int, outline, approved bool) (MemoryTextResult, error) {
	query := url.Values{"ref": {ref}}
	for name, set := range map[string]bool{"outline": outline, "approved": approved} {
		if set {
			query.Set(name, "true")
		}
	}
	if section != 0 {
		query.Set("section", strconv.Itoa(section))
	}
	var result MemoryTextResult
	err := c.do(ctx, http.MethodGet, "/v1/memory", query, nil, &result)
	return result, err
}

func (s *Server) memory() (Memory, *Error) {
	if s.sources.Memory == nil {
		return nil, notReady()
	}
	memory, err := s.sources.Memory()
	if err != nil || memory == nil {
		return nil, notReady()
	}
	return memory, nil
}

// searchDocuments answers documents search: the sections found and, as
// before sections existed, the documents that hold them.
func (s *Server) searchDocuments(ctx context.Context, c *call) (any, *Error) {
	query := c.request.URL.Query()
	kind := models.DocumentType(strings.ToUpper(strings.TrimSpace(query.Get("type"))))
	if kind != memoryapi.TypeOutcome {
		parsed, failed := parseDocumentType(query.Get("type"))
		if failed != nil {
			return nil, failed
		}
		kind = parsed
	}
	limit, failed := whole(query.Get("limit"), "limit")
	if failed != nil {
		return nil, failed
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	project, failed := s.resolveProject(ctx, records, query.Get("project"), c.scope)
	if failed != nil {
		return nil, failed
	}
	memory, failed := s.memory()
	if failed != nil {
		return nil, failed
	}
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	found, err := memory.Search(ctx, memoryapi.Search{
		ProjectID:  project,
		Reader:     memoryapi.Reader{ConversationID: c.scope.ConversationID},
		Text:       query.Get("q"),
		Type:       kind,
		Limit:      limit,
		Drafts:     query.Get("approved_only") != "true",
		Superseded: query.Get("all") == "true",
	})
	if err != nil {
		return nil, reasonError(err, "document")
	}
	listed, err := documents.List(ctx, documentapi.Query{ProjectID: project})
	if err != nil {
		return nil, reasonError(err, "document")
	}
	result := DocumentListResult{Documents: []DocumentView{}, Sections: &found}
	seen := map[string]bool{}
	for _, hit := range slices.Concat(found.Approved, found.Drafts, found.Superseded) {
		key, _, _ := strings.Cut(hit.Ref, "@")
		at := slices.IndexFunc(listed, func(summary documentapi.Summary) bool { return summary.Key == key })
		if at < 0 || seen[key] {
			continue
		}
		seen[key] = true
		view := summaryView(listed[at])
		view.Snippet = hit.Snippet
		result.Documents = append(result.Documents, view)
	}
	views := make([]*DocumentView, len(result.Documents))
	for i := range result.Documents {
		views[i] = &result.Documents[i]
	}
	if failed := s.orchestrated(ctx, project, views...); failed != nil {
		return nil, failed
	}
	return result, nil
}

func whole(raw, name string) (int, *Error) {
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 {
		return 0, failure(CodeInvalid, name+" must be a positive number")
	}
	return value, nil
}

// readMemory reads one reference. A document may be named by id, key or UID;
// a key alone means the latest revision, as documents get always has.
func (s *Server) readMemory(ctx context.Context, c *call) (any, *Error) {
	query := c.request.URL.Query()
	section, failed := whole(query.Get("section"), "section")
	if failed != nil {
		return nil, failed
	}
	memory, failed := s.memory()
	if failed != nil {
		return nil, failed
	}
	ref := strings.TrimSpace(query.Get("ref"))
	name, position := ref, ""
	if at := strings.IndexAny(ref, "@#"); at >= 0 {
		name, position = ref[:at], ref[at:]
	}
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	var project int64
	id, err := documents.Resolve(ctx, name)
	if err == nil {
		_, document, failed := s.document(ctx, c, strconv.FormatInt(id, 10), 0)
		if failed != nil {
			return nil, failure(CodeNotFound, ref+" was not found")
		}
		project, name = document.ProjectID, document.Key
	}
	if err != nil {
		// An outcome belongs to an issue: it is looked up in the agent's
		// project, or in the one its key names for an agent of all projects.
		records, failed := s.records()
		if failed != nil {
			return nil, failed
		}
		key := ""
		if c.scope.ProjectID == 0 {
			key, _, _ = strings.Cut(name, "-")
		}
		project, failed = s.resolveProject(ctx, records, key, c.scope)
		if failed != nil {
			return nil, failure(CodeNotFound, ref+" was not found")
		}
	}
	text, err := memory.Read(ctx, memoryapi.Read{
		ProjectID: project,
		Reader:    memoryapi.Reader{ConversationID: c.scope.ConversationID},
		Ref:       name + position,
		Section:   section,
		Latest:    query.Get("approved") != "true",
		Outline:   query.Get("outline") == "true",
	})
	if err != nil {
		return nil, reasonError(err, ref)
	}
	return MemoryTextResult{Text: text}, nil
}

// manifest resolves the context an issue is given. A request without one
// changes nothing.
func (s *Server) manifest(ctx context.Context, project int64, listed *models.ContextManifest) (*models.ContextManifest, *Error) {
	if listed == nil {
		return nil, nil
	}
	memory, failed := s.memory()
	if failed != nil {
		return nil, failed
	}
	resolved, err := memory.Resolve(ctx, project, *listed)
	if err != nil {
		return nil, reasonError(err, "context")
	}
	return &resolved, nil
}

// readManifest reads the file of --context; "-" is standard input.
func readManifest(file string) (*models.ContextManifest, *Error) {
	if file == "" {
		return nil, nil
	}
	content, failed := readMarkdown(file)
	if failed != nil {
		return nil, failed
	}
	var manifest models.ContextManifest
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return nil, failure(CodeInvalid, "the context manifest is not valid: "+err.Error())
	}
	return &manifest, nil
}

func printManifest(w io.Writer, manifest *models.ContextManifest) {
	if manifest == nil {
		return
	}
	fmt.Fprintf(w, "\nContext:\n")
	for _, entry := range manifest.Entries {
		ref := entry.Ref
		if entry.Section > 0 {
			ref += "#" + strconv.Itoa(entry.Section)
		}
		need := "optional"
		if entry.Required {
			need = "required"
		}
		fmt.Fprintf(w, "  %s  %s  %s\n", ref, strings.TrimSpace(entry.Status+" "+need), entry.Reason)
	}
}

func printFound(w io.Writer, found memoryapi.Found) {
	groups := []struct {
		heading string
		hits    []memoryapi.Hit
		total   int
	}{
		{"Approved", found.Approved, found.Matches.Approved},
		{"Outcomes (what agents reported, not decisions)", found.Outcomes, found.Matches.Outcomes},
		{"Drafts (not approved)", found.Drafts, found.Matches.Drafts},
		{"Superseded", found.Superseded, found.Matches.Superseded},
	}
	if found.AnyWord {
		fmt.Fprintln(w, "Nothing holds every word; these hold some of them.")
	}
	shown := 0
	var hidden []string
	for _, group := range groups {
		if more := group.total - len(group.hits); more > 0 {
			name, _, _ := strings.Cut(strings.ToLower(group.heading), " (")
			hidden = append(hidden, fmt.Sprintf("%d %s", more, name))
		}
		if len(group.hits) == 0 {
			continue
		}
		shown += len(group.hits)
		fmt.Fprintf(w, "%s\n", group.heading)
		for _, hit := range group.hits {
			title := oneLine(hit.Title)
			if hit.Heading != "" {
				title += " · " + oneLine(hit.Heading)
			}
			fmt.Fprintf(w, "  %s  %s, %d bytes  %s\n    %s\n", hit.Ref, hit.Type, hit.Bytes, title, hit.Snippet)
		}
	}
	if shown == 0 {
		fmt.Fprintln(w, "No documents.")
	}
	if len(hidden) > 0 {
		fmt.Fprintf(w, "Also matching: %s (--limit, --all, or --type for one kind)\n", strings.Join(hidden, ", "))
	}
	if shown > 0 {
		fmt.Fprintln(w, "Read one with 'antra documents get <reference>'.")
	}
}

func printText(w io.Writer, text memoryapi.Text) {
	fmt.Fprintf(w, "%s  %s · %s · %s\n", text.Ref, oneLine(text.Title), text.Type, text.Status)
	if text.Heading != "" {
		fmt.Fprintln(w, oneLine(text.Heading))
	}
	printStanding(w, text.Status, text.Approved, text.SupersededBy)
	if text.Redacted {
		fmt.Fprintln(w, "Secrets were taken out of this text.")
	}
	fmt.Fprintln(w)
	if len(text.Outline) > 0 {
		for _, section := range text.Outline {
			fmt.Fprintf(w, "%4d  %s (%d bytes)\n", section.Number, oneLine(section.Heading), section.Bytes)
		}
		return
	}
	fmt.Fprintln(w, strings.TrimRight(text.Content, "\n"))
}

// printStanding warns when a text is not a decision in force.
func printStanding(w io.Writer, status memoryapi.Status, approved int64, supersededBy string) {
	if status == memoryapi.StatusSuperseded {
		fmt.Fprintf(w, "Warning: superseded by %s.\n", supersededBy)
	}
	if status == memoryapi.StatusOutcome {
		fmt.Fprintln(w, "This is what agents reported for an accepted issue, not a decision.")
	}
	if status == memoryapi.StatusReviewed {
		fmt.Fprintln(w, "This is what agents reported for an issue that passed its review. The Owner has not accepted it, and it is not a decision.")
	}
	if status != memoryapi.StatusDraft && status != memoryapi.StatusHistorical {
		return
	}
	if approved == 0 {
		fmt.Fprintln(w, "Warning: no revision of this document is approved.")
		return
	}
	fmt.Fprintf(w, "Warning: this is not the approved revision, which is %d (--approved).\n", approved)
}
