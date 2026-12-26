package cli

import (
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
	Orchestrate(ctx context.Context, id int64, state models.Orchestration) (documentapi.Document, error)
	LinkIssue(ctx context.Context, link documentapi.IssueLink) error
	MayStart(ctx context.Context, issueID int64) error
	MayStartAfterReview(ctx context.Context, issueID int64, reviewed documentapi.Reviewed) ([]string, error)
	Templates() []documentapi.Template
	AddEvidence(ctx context.Context, add documentapi.AddEvidence) (documentapi.Evidence, error)
	Evidence(ctx context.Context, plan int64, filter documentapi.EvidenceFilter) ([]documentapi.Evidence, error)
	EvidenceItem(ctx context.Context, plan int64, key string) (documentapi.Evidence, error)
	// FollowUp reads a plan's home conversation and follow-ups; the CLI has no
	// way to change either.
	FollowUp(ctx context.Context, id int64) (documentapi.FollowUp, error)
}

// DocumentView is the CLI representation of a document. Content is the
// Markdown of revision Shown.
type DocumentView struct {
	ID               int64     `json:"id"`
	UID              string    `json:"uid"`
	Key              string    `json:"key"`
	Project          string    `json:"project"`
	Type             string    `json:"type"`
	Title            string    `json:"title"`
	Revision         int64     `json:"revision"`
	ApprovedRevision int64     `json:"approved_revision"`
	Orchestration    string    `json:"orchestration"`
	Author           string    `json:"author"`
	UpdatedAt        time.Time `json:"updated_at"`
	Snippet          string    `json:"snippet,omitempty"`
	Shown            int64     `json:"shown,omitempty"`
	Content          string    `json:"content,omitempty"`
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

// LinkRequest ties an issue to a plan with the issues it waits for.
type LinkRequest struct {
	DependsOn []string `json:"depends_on,omitempty"`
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
				result, err := client.ListDocuments(ctx, *project, *kind, "")
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printDocuments(w, result.Documents) }, nil
			}
		},
	},
	{
		name:    "search",
		summary: "Search titles and the latest Markdown for every word of a text",
		usage:   "antra documents search [--project <id|key>] [--type <type>] <text> [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			kind := fs.String("type", "", "only documents of this type: "+strings.Join(documentTypes, ", "))
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(args[0]) == "" {
					return nil, nil, failure(CodeUsage, "the search text is empty")
				}
				result, err := client.ListDocuments(ctx, *project, *kind, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printDocuments(w, result.Documents) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Print a document's Markdown, the latest revision unless --revision says otherwise",
		usage:   "antra documents get <id|key> [--revision <n>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			revision := fs.Int64("revision", 0, "revision number (default: the latest)")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetDocument(ctx, args[0], *revision)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printDocument(w, result.Document) }, nil
			}
		},
	},
	planStatusCommand,
	{
		name:    "history",
		summary: "List a document's revisions with their authors and approvals",
		usage:   "antra documents history <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetDocument(ctx, args[0], 0)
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
		usage:   "antra documents create --title <title> [--type <type>] [--file <path|->] [--project <id|key>] [--note <text>] [--plan <key> --verdict <verdict> --commit [<repository>=]<sha>]... [--json]",
		setup: func(fs *flag.FlagSet) action {
			title := fs.String("title", "", "document title (required)")
			kind := fs.String("type", "general", "document type: "+strings.Join(documentTypes, ", "))
			file := fs.String("file", "", "Markdown file, - for standard input (default: the type's template)")
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			note := fs.String("note", "", "what this revision is")
			report := reportFlags(fs)
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*title) == "" {
					return nil, nil, failure(CodeUsage, "--title is required")
				}
				write := DocumentWrite{Project: *project, Type: *kind, Title: *title, Note: *note}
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
		usage:   "antra documents update <id|key> --file <path|-> [--base <n>] [--title <title>] [--note <text>] [--plan <key>] [--verdict <verdict>] [--commit [<repository>=]<sha>]... [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			file := fs.String("file", "", "Markdown file, - for standard input (required)")
			base := fs.Int64("base", 0, "revision you edited; refused when another revision came after it (default: the latest)")
			title := fs.String("title", "", "new title (default: unchanged)")
			note := fs.String("note", "", "what changed")
			report := reportFlags(fs)
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*file) == "" {
					return nil, nil, failure(CodeUsage, "--file is required")
				}
				write := DocumentWrite{Title: *title, Note: *note, Base: *base}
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
		summary: "Tie an issue to a plan's approved revision, with the issues it waits for (Lead only)",
		usage:   "antra documents link <plan> <issue> [--depends-on <issue>[,<issue>]] [--json]",
		args:    2,
		setup: func(fs *flag.FlagSet) action {
			var dependsOn names
			fs.Var(&dependsOn, "depends-on", "issues that must be done before this one starts; repeat or comma separate")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.LinkIssue(ctx, args[0], args[1], dependsOn)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printWritten(w, "Linked "+args[1]+" to", result.Document) }, nil
			}
		},
	},
	{
		name:    "pause",
		summary: "Pause a plan: Antra starts none of its issues until the Owner resumes it (Lead only)",
		usage:   "antra documents pause <plan> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.PausePlan(ctx, args[0])
				if err != nil {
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

// ListDocuments lists or searches a project's documents.
func (c *Client) ListDocuments(ctx context.Context, project, kind, text string) (DocumentListResult, error) {
	query := url.Values{}
	if project != "" {
		query.Set("project", project)
	}
	if kind != "" {
		query.Set("type", kind)
	}
	if text != "" {
		query.Set("q", text)
	}
	var result DocumentListResult
	err := c.do(ctx, http.MethodGet, "/v1/documents", query, nil, &result)
	return result, err
}

// GetDocument reads a document at a revision, the latest when zero.
func (c *Client) GetDocument(ctx context.Context, ref string, revision int64) (DocumentResult, error) {
	query := url.Values{}
	if revision > 0 {
		query.Set("revision", strconv.FormatInt(revision, 10))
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

// LinkIssue ties an issue to a plan.
func (c *Client) LinkIssue(ctx context.Context, plan, issue string, dependsOn []string) (DocumentResult, error) {
	var result DocumentResult
	err := c.do(ctx, http.MethodPut, documentPath(plan)+"/issues/"+url.PathEscape(strings.TrimSpace(issue)), nil, LinkRequest{DependsOn: dependsOn}, &result)
	return result, err
}

// PausePlan pauses a plan's orchestration.
func (c *Client) PausePlan(ctx context.Context, plan string) (DocumentResult, error) {
	var result DocumentResult
	err := c.do(ctx, http.MethodPost, documentPath(plan)+"/pause", nil, struct{}{}, &result)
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

// documentError keeps the reason of a refused document write, which the
// agent needs to correct its request.
func documentError(err error) *Error {
	switch {
	case errors.Is(err, erp.InvalidArgument):
		return failure(CodeInvalid, err.Error())
	case errors.Is(err, erp.Conflict):
		return failure(CodeConflict, err.Error())
	case errors.Is(err, erp.NotFound):
		return failure(CodeNotFound, "document not found")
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
	found, err := documents.List(ctx, documentapi.Query{ProjectID: project, Type: kind, Text: query.Get("q")})
	if err != nil {
		return nil, documentError(err)
	}
	result := DocumentListResult{Documents: make([]DocumentView, 0, len(found))}
	for _, summary := range found {
		result.Documents = append(result.Documents, summaryView(summary))
	}
	return result, nil
}

// loadDocument resolves the document of the request path and checks that the
// grant covers its project; another project's document is reported missing,
// so a grant never learns what other projects hold.
func (s *Server) loadDocument(ctx context.Context, c *call, revision int64) (Documents, documentapi.Document, *Error) {
	documents, failed := s.documents()
	if failed != nil {
		return nil, documentapi.Document{}, failed
	}
	ref := c.request.PathValue("ref")
	id, err := documents.Resolve(ctx, ref)
	if err != nil {
		return nil, documentapi.Document{}, failure(CodeNotFound, fmt.Sprintf("document %s was not found", ref))
	}
	document, err := documents.Get(ctx, id, revision)
	if err != nil {
		return nil, documentapi.Document{}, documentError(err)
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
	_, document, failed := s.loadDocument(ctx, c, revision)
	if failed != nil {
		return nil, failed
	}
	return DocumentResult{Document: documentView(document)}, nil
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
	report, failed := s.report(ctx, documents, c, req)
	if failed != nil {
		return nil, failed
	}
	created, err := documents.Create(ctx, documentapi.Create{ProjectID: project, Type: kind, Title: req.Title, Content: content, Note: req.Note,
		Author: author, ConversationID: c.scope.ConversationID, Report: report})
	if err != nil {
		return nil, documentError(err)
	}
	return DocumentResult{Document: documentView(created)}, nil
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
	updated, err := documents.Update(ctx, documentapi.Update{DocumentID: current.ID, Base: base, Title: req.Title, Content: req.Content, Note: req.Note,
		Author: author, ConversationID: c.scope.ConversationID, Report: report})
	if err != nil {
		return nil, documentError(err)
	}
	return DocumentResult{Document: documentView(updated)}, nil
}

func (s *Server) linkDocumentIssue(ctx context.Context, c *call) (any, *Error) {
	var req LinkRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	documents, plan, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return nil, failed
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	if _, failed := requireLead(ctx, records, c.scope, "tie issues to a plan"); failed != nil {
		return nil, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	issue, failed := findIssue(issues, c.request.PathValue("issue"), c.scope)
	if failed != nil {
		return nil, failed
	}
	link := documentapi.IssueLink{DocumentID: plan.ID, IssueID: issue.ID}
	for _, ref := range req.DependsOn {
		dependency, failed := findIssue(issues, ref, c.scope)
		if failed != nil {
			return nil, failed
		}
		link.DependsOn = append(link.DependsOn, dependency.ID)
	}
	if err := documents.LinkIssue(ctx, link); err != nil {
		return nil, documentError(err)
	}
	s.notify(issue.ID)
	updated, err := documents.Get(ctx, plan.ID, 0)
	if err != nil {
		return nil, documentError(err)
	}
	return DocumentResult{Document: documentView(updated)}, nil
}

func (s *Server) pausePlan(ctx context.Context, c *call) (any, *Error) {
	documents, plan, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return nil, failed
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	if _, failed := requireLead(ctx, records, c.scope, "pause a plan"); failed != nil {
		return nil, failed
	}
	paused, err := documents.Orchestrate(ctx, plan.ID, models.OrchestrationPaused)
	if err != nil {
		return nil, documentError(err)
	}
	return DocumentResult{Document: documentView(paused)}, nil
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
		ID: summary.ID, UID: summary.UID, Key: summary.Key, Project: summary.ProjectKey, Type: strings.ToLower(string(summary.Type)), Title: summary.Title,
		Revision: summary.Revision, ApprovedRevision: summary.ApprovedRevision, Orchestration: string(summary.Orchestration), Author: summary.Author,
		UpdatedAt: summary.UpdatedAt, Snippet: summary.Snippet, Plan: summary.PlanKey,
	}
}

func documentView(document documentapi.Document) DocumentView {
	view := summaryView(document.Summary)
	view.Shown, view.Content, view.Issues, view.Revisions = document.Shown.Number, document.Shown.Content, document.Issues, document.Revisions
	view.Verdict, view.Commits = string(document.Shown.Subject.Verdict), document.Shown.Subject.Commits
	return view
}

func approval(document DocumentView) string {
	switch {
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
		if document.Snippet != "" {
			fmt.Fprintf(table, "\t\t\t\t%s\n", document.Snippet)
		}
	}
	_ = table.Flush()
}

func printDocument(w io.Writer, document DocumentView) {
	fmt.Fprintf(w, "%s  %s · %s · revision %d of %d · %s\n\n", document.Key, document.Title, document.Type, document.Shown, document.Revision, approval(document))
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
