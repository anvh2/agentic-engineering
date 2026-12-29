package cli

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// stdin is read by --file -; a variable so tests can replace it.
var stdin io.Reader = os.Stdin

// Documents reads and writes project documents through the document
// service, the same one the desktop Documents view uses.
type Documents interface {
	List(ctx context.Context, query documentapi.Query) ([]documentapi.Summary, error)
	Resolve(ctx context.Context, ref string) (int64, error)
	Get(ctx context.Context, id, revision int64) (documentapi.Document, error)
	Create(ctx context.Context, create documentapi.Create) (documentapi.Document, error)
	Update(ctx context.Context, update documentapi.Update) (documentapi.Document, error)
	Templates() []documentapi.Template
	AddEvidence(ctx context.Context, add documentapi.AddEvidence) (documentapi.Evidence, error)
	Evidence(ctx context.Context, plan int64, filter documentapi.EvidenceFilter) ([]documentapi.Evidence, error)
	EvidenceItem(ctx context.Context, plan int64, key string) (documentapi.Evidence, error)
}

// DocumentView is the CLI representation of a document. Content is the
// Markdown of revision Shown. Orchestration is that of a plan's objective.
type DocumentView struct {
	ID               int64     `json:"id"`
	UID              string    `json:"uid"`
	Key              string    `json:"key"`
	Project          string    `json:"project"`
	Type             string    `json:"type"`
	Title            string    `json:"title"`
	Revision         int64     `json:"revision"`
	ApprovedRevision int64     `json:"approved_revision"`
	Objective        string    `json:"objective,omitempty"`
	Orchestration    string    `json:"orchestration"`
	Author           string    `json:"author"`
	UpdatedAt        time.Time `json:"updated_at"`
	Snippet          string    `json:"snippet,omitempty"`
	// Supersedes is the document this one replaces once it is approved;
	// SupersededBy is the approved one that replaced this one.
	Supersedes   string `json:"supersedes,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
	Shown        int64  `json:"shown,omitempty"`
	Content      string `json:"content,omitempty"`
	// Plan, Verdict and Commits are those of a report, as of revision Shown.
	Plan      string                 `json:"plan,omitempty"`
	Verdict   string                 `json:"verdict,omitempty"`
	Commits   []models.ReportCommit  `json:"commits,omitempty"`
	Issues    []documentapi.Issue    `json:"issues,omitempty"`
	Revisions []documentapi.Revision `json:"revisions,omitempty"`
}

// DocumentListResult is the response of documents list and search.
type DocumentListResult struct {
	Documents []DocumentView `json:"documents"`
	// Sections are the sections a search found; nil for a list.
	Sections *memoryapi.Found `json:"sections,omitempty"`
}

// DocumentResult is the response of documents get, history, create and
// update.
type DocumentResult struct {
	Document DocumentView `json:"document"`
}

// TemplatesResult is the response of documents templates.
type TemplatesResult struct {
	Templates []documentapi.Template `json:"templates"`
}

// DocumentWrite is a new document or revision. Base is the revision the
// content was edited from; zero on an update means the latest.
type DocumentWrite struct {
	Project string `json:"project,omitempty"`
	Type    string `json:"type,omitempty"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content"`
	Note    string `json:"note,omitempty"`
	Base    int64  `json:"base,omitempty"`
	// Objective is the objective a new document joins. A plan without one
	// starts its own. Impact is MATERIAL (the default) or MINOR and says whether
	// a new revision changes what the Owner approved.
	Objective string `json:"objective,omitempty"`
	Impact    string `json:"impact,omitempty"`
	// Supersedes is the document a new one replaces once the Owner approves it.
	Supersedes string `json:"supersedes,omitempty"`
	// Plan, Verdict and Commits are those of a report; the service refuses
	// them for any other type.
	Plan    string               `json:"plan,omitempty"`
	Verdict string               `json:"verdict,omitempty"`
	Commits []documentapi.Commit `json:"commits,omitempty"`
}

// commitFlags collects the repeatable --commit [<repository>=]<sha>.
type commitFlags []documentapi.Commit

func (c *commitFlags) String() string {
	parts := make([]string, len(*c))
	for i, commit := range *c {
		parts[i] = commit.Repository + "=" + commit.SHA
	}
	return strings.Join(parts, ",")
}

func (c *commitFlags) Set(value string) error {
	repository, sha, named := strings.Cut(value, "=")
	if !named {
		repository, sha = "", value
	}
	repository, sha = strings.TrimSpace(repository), strings.TrimSpace(sha)
	if sha == "" || (named && repository == "") {
		return fmt.Errorf("%q is not [<repository>=]<sha>", value)
	}
	*c = append(*c, documentapi.Commit{Repository: repository, SHA: strings.ToLower(sha)})
	return nil
}

// reportFlags registers the flags of a report and returns what they gave.
func reportFlags(fs *flag.FlagSet) func(*DocumentWrite) *Error {
	plan := fs.String("plan", "", "report: the key of the plan it verifies, such as AEP-PLAN-3")
	verdict := fs.String("verdict", "", "report: "+strings.Join(verdictWords, ", "))
	var commits commitFlags
	fs.Var(&commits, "commit", "report: a commit it verified, [<repository>=]<sha>, one per repository; repeat for each (the repository may be left out in a single-repository project)")
	return func(write *DocumentWrite) *Error {
		write.Plan = strings.TrimSpace(*plan)
		if *verdict != "" {
			upper := strings.ToUpper(strings.TrimSpace(*verdict))
			if !slices.Contains(verdictWords, upper) {
				return failure(CodeInvalid, "verdict must be one of "+strings.Join(verdictWords, ", "))
			}
			write.Verdict = upper
		}
		write.Commits = commits
		return nil
	}
}

var verdictWords = func() []string {
	words := make([]string, len(models.ReportVerdicts))
	for i, verdict := range models.ReportVerdicts {
		words[i] = string(verdict)
	}
	return words
}()

// report turns the report fields of a request into the service's; it is nil
// when the request names none, and the service then requires none for the
// type.
func (s *Server) report(ctx context.Context, documents Documents, c *call, req DocumentWrite) (*documentapi.Report, *Error) {
	if req.Plan == "" && req.Verdict == "" && len(req.Commits) == 0 {
		return nil, nil
	}
	report := &documentapi.Report{Verdict: models.ReportVerdict(strings.ToUpper(strings.TrimSpace(req.Verdict))), Commits: req.Commits}
	if req.Plan != "" {
		id, err := documents.Resolve(ctx, req.Plan)
		if err != nil {
			return nil, failure(CodeNotFound, fmt.Sprintf("plan %s was not found", req.Plan))
		}
		plan, err := documents.Get(ctx, id, 0)
		if err != nil || !c.scope.allows(plan.ProjectID) {
			return nil, failure(CodeNotFound, fmt.Sprintf("plan %s was not found", req.Plan))
		}
		report.PlanID = plan.ID
	}
	return report, nil
}

var documentTypes = func() []string {
	names := make([]string, len(models.DocumentTypes))
	for i, kind := range models.DocumentTypes {
		names[i] = strings.ToLower(string(kind))
	}
	return names
}()

var documentCommands = []command{
	{
		name:    "list",
		summary: "List a project's documents, newest change first",
		usage:   "antra documents list [--project <id|key>] [--type <type>] [--json]",
		setup: func(fs *flag.FlagSet) action {
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			kind := fs.String("type", "", "only documents of this type: "+strings.Join(documentTypes, ", "))
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				result, err := client.ListDocuments(ctx, *project, *kind)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printDocuments(w, result.Documents) }, nil
			}
		},
	},
	{
		name:    "search",
		summary: "Find the sections of documents and finished issues that hold every word of a text, approved ones first",
		usage:   "antra documents search [--project <id|key>] [--type <type>|outcome] [--limit <n>] [--approved-only] [--all] <text> [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			kind := fs.String("type", "", "only documents of this type: "+strings.Join(documentTypes, ", ")+"; or outcome, for what finished issues reported")
			limit := fs.Int("limit", memoryapi.DefaultHits, "most sections to print, up to "+strconv.Itoa(memoryapi.MaxHits))
			approvedOnly := fs.Bool("approved-only", false, "leave out drafts")
			all := fs.Bool("all", false, "also superseded documents")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(args[0]) == "" {
					return nil, nil, failure(CodeUsage, "the search text is empty")
				}
				result, err := client.SearchDocuments(ctx, *project, *kind, args[0], *limit, *approvedOnly, *all)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printFound(w, *result.Sections) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Print a document's Markdown, the latest revision unless told otherwise, or one section of it",
		usage:   "antra documents get <id|key|reference> [--approved | --revision <n>] [--outline | --section <n>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			revision := fs.Int64("revision", 0, "revision number (default: the latest)")
			approved := fs.Bool("approved", false, "the approved revision instead of the latest")
			section := fs.Int("section", 0, "only this section, by its number in the outline")
			outline := fs.Bool("outline", false, "the numbered sections with their sizes, without the text")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				ref := strings.TrimSpace(args[0])
				if *approved && *revision != 0 {
					return nil, nil, failure(CodeUsage, "--approved and --revision name different revisions; use one")
				}
				if *section != 0 || *outline || strings.ContainsAny(ref, "@#") {
					if *revision != 0 {
						ref = fmt.Sprintf("%s@r%d", ref, *revision)
					}
					result, err := client.ReadMemory(ctx, ref, *section, *outline, *approved)
					if err != nil {
						return nil, nil, err
					}
					return result, func(w io.Writer) { printText(w, result.Text) }, nil
				}
				result, err := client.GetDocument(ctx, ref, *revision, *approved)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printDocument(w, result.Document) }, nil
			}
		},
	},
	{
		name:    "status",
		summary: "Older form of 'antra objective status', on the objective of a plan",
		usage:   "antra documents status <plan> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				var result PlanStatusResult
				if err := client.do(ctx, http.MethodGet, documentPath(args[0])+"/status", nil, nil, &result); err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveStatus(w, result.Plan.ObjectiveStatusView) }, nil
			}
		},
	},
	{
		name:    "history",
		summary: "List a document's revisions with their authors and approvals",
		usage:   "antra documents history <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetDocument(ctx, args[0], 0, false)
				if err != nil {
					return nil, nil, err
				}
				result.Document.Content = ""
				return result, func(w io.Writer) { printHistory(w, result.Document) }, nil
			}
		},
	},
	{
		name:    "create",
		summary: "Create a document from a Markdown file, or from the type's template without one",
		usage:   "antra documents create --title <title> [--type <type>] [--file <path|->] [--objective <key>] [--supersedes <key>] [--project <id|key>] [--note <text>] [--plan <key> --verdict <verdict> --commit [<repository>=]<sha>]... [--json]",
		setup: func(fs *flag.FlagSet) action {
			title := fs.String("title", "", "document title (required)")
			kind := fs.String("type", "general", "document type: "+strings.Join(documentTypes, ", "))
			file := fs.String("file", "", "Markdown file, - for standard input (default: the type's template)")
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			note := fs.String("note", "", "what this revision is")
			objective := fs.String("objective", "", "objective the document belongs to, such as AEP-OBJ-1 (Lead only); a plan without one starts its own")
			supersedes := fs.String("supersedes", "", "document this one replaces, such as AEP-DECISION-2; it takes effect when the Owner approves the new one")
			report := reportFlags(fs)
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*title) == "" {
					return nil, nil, failure(CodeUsage, "--title is required")
				}
				write := DocumentWrite{
					Project:    *project,
					Type:       *kind,
					Title:      *title,
					Note:       *note,
					Objective:  *objective,
					Supersedes: *supersedes,
				}
				if failed := report(&write); failed != nil {
					return nil, nil, failed
				}
				content, failed := readMarkdown(*file)
				if failed != nil {
					return nil, nil, failed
				}
				write.Content = content
				result, err := client.CreateDocument(ctx, write)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printWritten(w, "Created", result.Document) }, nil
			}
		},
	},
	{
		name:    "update",
		summary: "Store a new revision from a Markdown file; approved revisions never change",
		usage:   "antra documents update <id|key> --file <path|-> [--base <n>] [--title <title>] [--note <text>] [--impact material|minor] [--plan <key>] [--verdict <verdict>] [--commit [<repository>=]<sha>]... [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			file := fs.String("file", "", "Markdown file, - for standard input (required)")
			base := fs.Int64("base", 0, "revision you edited; refused when another revision came after it (default: the latest)")
			title := fs.String("title", "", "new title (default: unchanged)")
			note := fs.String("note", "", "what changed")
			impact := fs.String("impact", "", "minor when the revision changes nothing the Owner approved (default: material, which needs a new approval)")
			report := reportFlags(fs)
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*file) == "" {
					return nil, nil, failure(CodeUsage, "--file is required")
				}
				write := DocumentWrite{Title: *title, Note: *note, Base: *base, Impact: *impact}
				if failed := report(&write); failed != nil {
					return nil, nil, failed
				}
				content, failed := readMarkdown(*file)
				if failed != nil {
					return nil, nil, failed
				}
				write.Content = content
				result, err := client.UpdateDocument(ctx, args[0], write)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printWritten(w, "Stored", result.Document) }, nil
			}
		},
	},
	{
		name:    "link",
		summary: "Older form of 'antra objective link', on the objective of a plan",
		usage:   "antra documents link <plan> <issue> [--depends-on <issue>[,<issue>]] [--json]",
		args:    2,
		setup: func(fs *flag.FlagSet) action {
			var dependsOn names
			fs.Var(&dependsOn, "depends-on", "issues this one waits for; repeat or comma separate")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				var result DocumentResult
				path := documentPath(args[0]) + "/issues/" + url.PathEscape(strings.TrimSpace(args[1]))
				if err := client.do(ctx, http.MethodPut, path, nil, LinkRequest{DependsOn: dependsOn}, &result); err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printWritten(w, "Linked "+args[1]+" to", result.Document) }, nil
			}
		},
	},
	{
		name:    "pause",
		summary: "Older form of 'antra objective pause', on the objective of a plan",
		usage:   "antra documents pause <plan> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				var result DocumentResult
				if err := client.do(ctx, http.MethodPost, documentPath(args[0])+"/pause", nil, struct{}{}, &result); err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printWritten(w, "Paused", result.Document) }, nil
			}
		},
	},
	{
		name:    "templates",
		summary: "List the document templates",
		usage:   "antra documents templates [--json]",
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				var result TemplatesResult
				if err := client.do(ctx, http.MethodGet, "/v1/document-templates", nil, nil, &result); err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) {
					for _, template := range result.Templates {
						fmt.Fprintf(w, "%s (%s)\n", template.Name, strings.ToLower(string(template.Type)))
					}
				}, nil
			}
		},
	},
}

func readMarkdown(file string) (string, *Error) {
	if file == "" {
		return "", nil
	}
	var content []byte
	var err error
	if file == "-" {
		content, err = io.ReadAll(io.LimitReader(stdin, documentapi.MaxContentBytes+1))
	} else {
		content, err = os.ReadFile(file)
	}
	if err != nil {
		return "", failure(CodeUsage, "read "+file+": "+err.Error())
	}
	if len(content) > documentapi.MaxContentBytes {
		return "", failure(CodeInvalid, fmt.Sprintf("the Markdown is longer than %d KiB", documentapi.MaxContentBytes/1024))
	}
	return string(content), nil
}

func documentPath(ref string) string {
	return "/v1/documents/" + url.PathEscape(strings.TrimSpace(ref))
}

// ListDocuments lists a project's documents.
func (c *Client) ListDocuments(ctx context.Context, project, kind string) (DocumentListResult, error) {
	query := url.Values{}
	if project != "" {
		query.Set("project", project)
	}
	if kind != "" {
		query.Set("type", kind)
	}
	var result DocumentListResult
	err := c.do(ctx, http.MethodGet, "/v1/documents", query, nil, &result)
	return result, err
}

// GetDocument reads a document at a revision or at its approved one, the
// latest when neither is asked for.
func (c *Client) GetDocument(ctx context.Context, ref string, revision int64, approved bool) (DocumentResult, error) {
	query := url.Values{}
	if revision > 0 {
		query.Set("revision", strconv.FormatInt(revision, 10))
	}
	if approved {
		query.Set("approved", "true")
	}
	var result DocumentResult
	err := c.do(ctx, http.MethodGet, documentPath(ref), query, nil, &result)
	return result, err
}

// CreateDocument creates a document.
func (c *Client) CreateDocument(ctx context.Context, req DocumentWrite) (DocumentResult, error) {
	var result DocumentResult
	err := c.do(ctx, http.MethodPost, "/v1/documents", nil, req, &result)
	return result, err
}

// UpdateDocument stores a new revision.
func (c *Client) UpdateDocument(ctx context.Context, ref string, req DocumentWrite) (DocumentResult, error) {
	var result DocumentResult
	err := c.do(ctx, http.MethodPost, documentPath(ref)+"/revisions", nil, req, &result)
	return result, err
}

func (s *Server) documents() (Documents, *Error) {
	if s.sources.Documents == nil {
		return nil, notReady()
	}
	documents, err := s.sources.Documents()
	if err != nil || documents == nil {
		return nil, notReady()
	}
	return documents, nil
}

// reasonError keeps the reason of a refused write, which the agent needs to
// correct its request. what names the record that may be missing.
func reasonError(err error, what string) *Error {
	if errors.Is(err, erp.InvalidArgument) {
		return failure(CodeInvalid, err.Error())
	}
	if errors.Is(err, erp.Conflict) {
		return failure(CodeConflict, err.Error())
	}
	if errors.Is(err, erp.NotFound) {
		return failure(CodeNotFound, what+" not found")
	}
	return serviceError(err)
}

func parseDocumentType(raw string) (models.DocumentType, *Error) {
	kind := models.DocumentType(strings.ToUpper(strings.TrimSpace(raw)))
	if kind == "" {
		return "", nil
	}
	for _, known := range models.DocumentTypes {
		if kind == known {
			return kind, nil
		}
	}
	return "", failure(CodeInvalid, "type must be one of "+strings.Join(documentTypes, ", "))
}

func (s *Server) listDocuments(ctx context.Context, c *call) (any, *Error) {
	query := c.request.URL.Query()
	if query.Get("q") != "" {
		return s.searchDocuments(ctx, c)
	}
	kind, failed := parseDocumentType(query.Get("type"))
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
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	found, err := documents.List(ctx, documentapi.Query{ProjectID: project, Type: kind})
	if err != nil {
		return nil, reasonError(err, "document")
	}
	result := DocumentListResult{Documents: make([]DocumentView, 0, len(found))}
	for _, summary := range found {
		result.Documents = append(result.Documents, summaryView(summary))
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

// loadDocument resolves the document of the request path and checks that the
// grant covers its project; another project's document is reported missing,
// so a grant never learns what other projects hold.
func (s *Server) loadDocument(ctx context.Context, c *call, revision int64) (Documents, documentapi.Document, *Error) {
	return s.document(ctx, c, c.request.PathValue("ref"), revision)
}

func (s *Server) document(ctx context.Context, c *call, ref string, revision int64) (Documents, documentapi.Document, *Error) {
	documents, failed := s.documents()
	if failed != nil {
		return nil, documentapi.Document{}, failed
	}
	id, err := documents.Resolve(ctx, ref)
	if err != nil {
		return nil, documentapi.Document{}, failure(CodeNotFound, fmt.Sprintf("document %s was not found", ref))
	}
	document, err := documents.Get(ctx, id, revision)
	if err != nil {
		return nil, documentapi.Document{}, reasonError(err, "document")
	}
	if !c.scope.allows(document.ProjectID) {
		return nil, documentapi.Document{}, failure(CodeNotFound, fmt.Sprintf("document %s was not found", ref))
	}
	return documents, document, nil
}

func (s *Server) getDocument(ctx context.Context, c *call) (any, *Error) {
	var revision int64
	if raw := c.request.URL.Query().Get("revision"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, failure(CodeInvalid, "revision must be a positive number")
		}
		revision = parsed
	}
	documents, document, failed := s.loadDocument(ctx, c, revision)
	if failed != nil {
		return nil, failed
	}
	if c.request.URL.Query().Get("approved") == "true" {
		if document.ApprovedRevision == 0 {
			return nil, failure(CodeConflict, document.Key+" has no approved revision")
		}
		approved, err := documents.Get(ctx, document.ID, document.ApprovedRevision)
		if err != nil {
			return nil, reasonError(err, "document")
		}
		document = approved
	}
	return s.documentResult(ctx, document)
}

// author names the agent of the grant; the name comes from the team records.
func (s *Server) author(ctx context.Context, c *call) (documentapi.Author, *Error) {
	records, failed := s.records()
	if failed != nil {
		return documentapi.Author{}, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return documentapi.Author{}, failed
	}
	name := c.scope.AgentName
	for _, agent := range agents {
		if agent.ID == c.scope.AgentID {
			name = agent.Username
		}
	}
	if name == "" {
		name = "agent"
	}
	return documentapi.Author{Name: name, Actor: models.ActorRuntime}, nil
}

func (s *Server) createDocument(ctx context.Context, c *call) (any, *Error) {
	var req DocumentWrite
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	kind, failed := parseDocumentType(req.Type)
	if failed != nil {
		return nil, failed
	}
	if kind == "" {
		kind = models.DocumentTypeGeneral
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	project, failed := s.resolveProject(ctx, records, req.Project, c.scope)
	if failed != nil {
		return nil, failed
	}
	author, failed := s.author(ctx, c)
	if failed != nil {
		return nil, failed
	}
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	content := req.Content
	if content == "" {
		for _, template := range documents.Templates() {
			if template.Type == kind {
				content = strings.Replace(template.Content, "# Title", "# "+strings.TrimSpace(req.Title), 1)
				break
			}
		}
	}
	var objectiveID int64
	if strings.TrimSpace(req.Objective) != "" {
		_, objective, failed := s.objective(ctx, c, req.Objective)
		if failed != nil {
			return nil, failed
		}
		if _, _, failed := s.leadBy(ctx, c, "write documents of an objective", ""); failed != nil {
			return nil, failed
		}
		objectiveID = objective.ID
		// A report of an objective verifies the objective's plan.
		if kind == models.DocumentTypeReport && req.Plan == "" {
			req.Plan = objective.Plan
		}
	}
	report, failed := s.report(ctx, documents, c, req)
	if failed != nil {
		return nil, failed
	}
	var supersedesID int64
	if strings.TrimSpace(req.Supersedes) != "" {
		_, replaced, failed := s.document(ctx, c, strings.TrimSpace(req.Supersedes), 0)
		if failed != nil {
			return nil, failed
		}
		supersedesID = replaced.ID
	}
	create := documentapi.Create{
		ProjectID:      project,
		Type:           kind,
		Title:          req.Title,
		Content:        content,
		Note:           req.Note,
		Author:         author,
		ConversationID: c.scope.ConversationID,
		Report:         report,
		ObjectiveID:    objectiveID,
		SupersedesID:   supersedesID,
	}
	created, err := documents.Create(ctx, create)
	if err != nil {
		return nil, reasonError(err, "document")
	}
	return s.documentResult(ctx, created)
}

func (s *Server) updateDocument(ctx context.Context, c *call) (any, *Error) {
	var req DocumentWrite
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	documents, current, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return nil, failed
	}
	author, failed := s.author(ctx, c)
	if failed != nil {
		return nil, failed
	}
	base := req.Base
	if base == 0 {
		base = current.Revision
	}
	report, failed := s.report(ctx, documents, c, req)
	if failed != nil {
		return nil, failed
	}
	update := documentapi.Update{
		DocumentID:     current.ID,
		Base:           base,
		Title:          req.Title,
		Content:        req.Content,
		Note:           req.Note,
		Author:         author,
		ConversationID: c.scope.ConversationID,
		Report:         report,
		Impact:         models.RevisionImpact(strings.ToUpper(strings.TrimSpace(req.Impact))),
	}
	updated, err := documents.Update(ctx, update)
	if err != nil {
		return nil, reasonError(err, "document")
	}
	return s.documentResult(ctx, updated)
}

// planObjective reads the plan in the request path. The older plan commands
// act on its objective, so there is one orchestration (ADR-027).
func (s *Server) planObjective(ctx context.Context, c *call) (documentapi.Document, *Error) {
	_, plan, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return documentapi.Document{}, failed
	}
	if plan.Type != models.DocumentTypePlan {
		return documentapi.Document{}, failure(CodeInvalid, plan.Key+" is not a plan")
	}
	return plan, nil
}

func (s *Server) linkPlanIssue(ctx context.Context, c *call) (any, *Error) {
	plan, failed := s.planObjective(ctx, c)
	if failed != nil {
		return nil, failed
	}
	if _, failed := s.linkIssue(ctx, c, plan.ObjectiveKey); failed != nil {
		return nil, failed
	}
	return s.getDocument(ctx, c)
}

func (s *Server) pausePlan(ctx context.Context, c *call) (any, *Error) {
	plan, failed := s.planObjective(ctx, c)
	if failed != nil {
		return nil, failed
	}
	if _, failed := s.orchestrate(ctx, c, plan.ObjectiveKey, ObjectiveControl{State: string(models.OrchestrationPaused)}); failed != nil {
		return nil, failed
	}
	return s.getDocument(ctx, c)
}

func (s *Server) planStatus(ctx context.Context, c *call) (any, *Error) {
	plan, failed := s.planObjective(ctx, c)
	if failed != nil {
		return nil, failed
	}
	status, failed := s.objectiveStatus(ctx, c, plan.ObjectiveKey)
	if failed != nil {
		return nil, failed
	}
	view := PlanStatusView{
		ObjectiveStatusView: status,
		Key:                 plan.Key,
		Title:               plan.Title,
		Objective:           status.Key,
		Revision:            plan.Revision,
		ApprovedRevision:    plan.ApprovedRevision,
		Done:                status.Progress.Done,
		Home:                status.Conversation,
	}
	return PlanStatusResult{Plan: view}, nil
}

// orchestrated fills the orchestration of plans, which their objectives hold.
func (s *Server) orchestrated(ctx context.Context, project int64, views ...*DocumentView) *Error {
	states := map[string]models.Orchestration{}
	if s.sources.Objectives != nil {
		objectives, failed := s.objectives()
		if failed != nil {
			return failed
		}
		found, err := objectives.List(ctx, objectiveapi.Query{ProjectID: project})
		if err != nil {
			return reasonError(err, "objective")
		}
		for _, objective := range found {
			states[objective.Plan] = objective.Orchestration
		}
	}
	for _, view := range views {
		view.Orchestration = string(cmp.Or(states[view.Key], models.OrchestrationIdle))
	}
	return nil
}

func (s *Server) documentTemplates(_ context.Context, _ *call) (any, *Error) {
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	return TemplatesResult{Templates: documents.Templates()}, nil
}

func summaryView(summary documentapi.Summary) DocumentView {
	return DocumentView{
		ID:               summary.ID,
		UID:              summary.UID,
		Key:              summary.Key,
		Project:          summary.ProjectKey,
		Type:             strings.ToLower(string(summary.Type)),
		Title:            summary.Title,
		Revision:         summary.Revision,
		ApprovedRevision: summary.ApprovedRevision,
		Objective:        summary.ObjectiveKey,
		Author:           summary.Author,
		UpdatedAt:        summary.UpdatedAt,
		Snippet:          summary.Snippet,
		Supersedes:       summary.Supersedes,
		SupersededBy:     summary.SupersededBy,
		Plan:             summary.PlanKey,
	}
}

func (s *Server) documentResult(ctx context.Context, document documentapi.Document) (any, *Error) {
	view := documentView(document)
	if failed := s.orchestrated(ctx, document.ProjectID, &view); failed != nil {
		return nil, failed
	}
	return DocumentResult{Document: view}, nil
}

func documentView(document documentapi.Document) DocumentView {
	view := summaryView(document.Summary)
	view.Shown, view.Content, view.Issues, view.Revisions = document.Shown.Number, document.Shown.Content, document.Issues, document.Revisions
	view.Verdict, view.Commits = string(document.Shown.Subject.Verdict), document.Shown.Subject.Commits
	return view
}

func approval(document DocumentView) string {
	switch {
	case document.SupersededBy != "":
		return "superseded by " + document.SupersededBy
	case document.ApprovedRevision == 0:
		return "not approved"
	case document.ApprovedRevision == document.Revision:
		return "approved"
	}
	return fmt.Sprintf("revision %d approved", document.ApprovedRevision)
}

func printDocuments(w io.Writer, documents []DocumentView) {
	if len(documents) == 0 {
		fmt.Fprintln(w, "No documents.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "KEY\tTYPE\tREV\tAPPROVAL\tTITLE")
	for _, document := range documents {
		fmt.Fprintf(table, "%s\t%s\t%d\t%s\t%s\n", document.Key, document.Type, document.Revision, approval(document), oneLine(document.Title))
	}
	_ = table.Flush()
}

func printDocument(w io.Writer, document DocumentView) {
	fmt.Fprintf(w, "%s  %s · %s · revision %d of %d · %s\n\n", document.Key, document.Title, document.Type, document.Shown, document.Revision, approval(document))
	if document.ApprovedRevision > 0 && document.Shown != document.ApprovedRevision {
		fmt.Fprintf(w, "Warning: this is not the approved revision, which is %d (--approved).\n\n", document.ApprovedRevision)
	}
	if document.Supersedes != "" {
		fmt.Fprintf(w, "Supersedes %s once approved.\n\n", document.Supersedes)
	}
	if document.Plan != "" {
		fmt.Fprintf(w, "Verifies %s: %s\n", document.Plan, document.Verdict)
		for _, commit := range document.Commits {
			fmt.Fprintf(w, "  %s at %s\n", commit.Repository, commit.SHA)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, strings.TrimRight(document.Content, "\n"))
	if len(document.Issues) > 0 {
		fmt.Fprintln(w, "\nIssues:")
		for _, issue := range document.Issues {
			waits := ""
			if len(issue.DependsOn) > 0 {
				waits = " after " + strings.Join(issue.DependsOn, ", ")
			}
			fmt.Fprintf(w, "  %s %s (%s)%s\n", issue.Key, issue.Title, issue.Status, waits)
		}
	}
}

func printHistory(w io.Writer, document DocumentView) {
	fmt.Fprintf(w, "%s  %s\n", document.Key, document.Title)
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "REV\tAUTHOR\tCREATED\tAPPROVED\tNOTE")
	for _, revision := range document.Revisions {
		approved := "-"
		if revision.ApprovedAt != nil {
			approved = revision.ApprovedAt.Format(time.RFC3339) + " by " + revision.ApprovedBy
		}
		fmt.Fprintf(table, "%d\t%s\t%s\t%s\t%s\n", revision.Number, revision.Author, revision.CreatedAt.Format(time.RFC3339), approved, oneLine(revision.Note))
	}
	_ = table.Flush()
}

func printWritten(w io.Writer, verb string, document DocumentView) {
	fmt.Fprintf(w, "%s %s revision %d (%s): %s\n", verb, document.Key, document.Revision, approval(document), document.Title)
}
