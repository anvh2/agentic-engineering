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
	"strings"
	"text/tabwriter"
	"time"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// MaxScreenshotRequestBytes bounds the request of the screenshot route: an
// image of at most documentapi.MaxImageBytes as base64, with its caption. Every
// other route keeps MaxRequestBytes.
const MaxScreenshotRequestBytes = 4 << 20

// CI reads a pull request's checks on GitHub. Remote names the GitHub
// repository a checkout's remote points at.
type CI interface {
	Remote(ctx context.Context, dir string) (deliveryapi.HostedRepository, error)
	Checks(ctx context.Context, repository deliveryapi.HostedRepository, number int) (deliveryapi.PullRequestChecks, error)
}

// EvidenceView is the CLI representation of an evidence record. Image is set
// by show only.
type EvidenceView struct {
	Key         string                `json:"key"`
	Plan        string                `json:"plan"`
	Kind        string                `json:"kind"`
	Provenance  string                `json:"provenance"`
	RecordedBy  string                `json:"recorded_by"`
	Role        string                `json:"role"`
	Repository  string                `json:"repository,omitempty"`
	Commit      string                `json:"commit,omitempty"`
	Dirty       bool                  `json:"dirty,omitempty"`
	Summary     string                `json:"summary"`
	Detail      models.EvidenceDetail `json:"detail"`
	Output      string                `json:"output,omitempty"`
	HasImage    bool                  `json:"has_image,omitempty"`
	ImageMime   string                `json:"image_mime,omitempty"`
	ImageSHA256 string                `json:"image_sha256,omitempty"`
	CreatedAt   time.Time             `json:"created_at"`
	Image       []byte                `json:"image,omitempty"`
}

// EvidenceResult is the response of evidence add, ci and show.
type EvidenceResult struct {
	Evidence EvidenceView `json:"evidence"`
}

// EvidenceListResult is the response of evidence list.
type EvidenceListResult struct {
	Evidence []EvidenceView `json:"evidence"`
}

// EvidenceWrite is a check, a screenshot or a note. The repository, the
// commit and the dirty flag are read from the checkout the agent works in;
// who recorded it is never part of the request.
type EvidenceWrite struct {
	Kind       string `json:"kind,omitempty"`
	Repository string `json:"repository,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Dirty      bool   `json:"dirty,omitempty"`
	// Summary is the command of a check, the caption of a screenshot or the
	// body of a note.
	Summary    string `json:"summary"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Scenario   string `json:"scenario,omitempty"`
	Output     string `json:"output,omitempty"`
	Image      []byte `json:"image,omitempty"`
}

// CIRequest asks the server to read a pull request's checks.
type CIRequest struct {
	PR         int    `json:"pr"`
	Repository string `json:"repository,omitempty"`
}

const (
	kindCheck      = "check"
	kindScreenshot = "screenshot"
	kindNote       = "note"
)

// flagsOf lists the flags each kind of evidence accepts besides --plan,
// --kind, --json and --timeout; any other flag is a usage error, so a
// mistyped command is not recorded as something else.
var flagsOf = map[string][]string{
	kindCheck:      {"command", "exit", "output", "duration", "repository"},
	kindScreenshot: {"file", "caption", "scenario", "repository"},
	kindNote:       {"body"},
}

var evidenceCommands = []command{
	{
		name:    "add",
		summary: "Record a check you ran, a screenshot or a note as evidence of a plan",
		usage: "antra evidence add --plan <key> --kind check --command <text> --exit <n> [--output <file>] [--duration <d>] [--repository <name>] [--json]\n" +
			"  antra evidence add --plan <key> --kind screenshot --file <png|jpeg> --caption <text> [--scenario <text>] [--repository <name>] [--json]\n" +
			"  antra evidence add --plan <key> --kind note --body <text> [--json]",
		setup: func(fs *flag.FlagSet) action {
			plan := fs.String("plan", "", "plan key, such as AEP-PLAN-3 (required)")
			kind := fs.String("kind", "", "check, screenshot or note (required); CI is read by 'antra evidence ci'")
			text := fs.String("command", "", "check: the command you ran, at most 2 KB")
			exit := fs.Int("exit", 0, "check: its exit code (required)")
			output := fs.String("output", "", "check: a file with its output; the last 16 KB are kept")
			duration := fs.Duration("duration", 0, "check: how long it took, such as 1m30s")
			repository := fs.String("repository", "", "repository name; default: the repository of the working directory")
			file := fs.String("file", "", "screenshot: a PNG or JPEG file of at most 2 MB")
			caption := fs.String("caption", "", "screenshot: what it shows, at most 500 bytes")
			scenario := fs.String("scenario", "", "screenshot: the scenario it shows")
			body := fs.String("body", "", "note: the text, at most 4 KB")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				given := map[string]bool{}
				fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
				write, failed := buildEvidence(given, *kind, *text, *exit, *output, *duration, *file, *caption, *scenario, *body)
				if failed != nil {
					return nil, nil, failed
				}
				if strings.TrimSpace(*plan) == "" {
					return nil, nil, failure(CodeUsage, "--plan is required")
				}
				if write.Kind != kindNote {
					if failed := bindToCheckout(ctx, client, *plan, *repository, &write); failed != nil {
						return nil, nil, failed
					}
				}
				result, err := client.AddEvidence(ctx, *plan, write)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printRecorded(w, result.Evidence) }, nil
			}
		},
	},
	{
		name:    "ci",
		summary: "Have Antra read a pull request's CI checks and record them as evidence",
		usage:   "antra evidence ci --plan <key> --pr <n> [--repository <name>] [--json]",
		setup: func(fs *flag.FlagSet) action {
			plan := fs.String("plan", "", "plan key, such as AEP-PLAN-3 (required)")
			pr := fs.Int("pr", 0, "pull request number (required)")
			repository := fs.String("repository", "", "repository name; default: the project's only repository with a GitHub remote")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*plan) == "" {
					return nil, nil, failure(CodeUsage, "--plan is required")
				}
				if *pr <= 0 {
					return nil, nil, failure(CodeUsage, "--pr must be a pull request number")
				}
				result, err := client.AddCIEvidence(ctx, *plan, CIRequest{PR: *pr, Repository: *repository})
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printRecorded(w, result.Evidence) }, nil
			}
		},
	},
	{
		name:    "list",
		summary: "List a plan's evidence, oldest first",
		usage:   "antra evidence list --plan <key> [--commit <sha>] [--repository <name>] [--kind <kind>] [--json]",
		setup: func(fs *flag.FlagSet) action {
			plan := fs.String("plan", "", "plan key, such as AEP-PLAN-3 (required)")
			commit := fs.String("commit", "", "only evidence of this commit; a prefix is enough")
			repository := fs.String("repository", "", "only evidence of this repository")
			kind := fs.String("kind", "", "only evidence of this kind: ci, check, screenshot or note")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*plan) == "" {
					return nil, nil, failure(CodeUsage, "--plan is required")
				}
				if *kind != "" && !slices.Contains(evidenceKindWords(), strings.ToLower(*kind)) {
					return nil, nil, failure(CodeUsage, "--kind must be one of "+strings.Join(evidenceKindWords(), ", "))
				}
				result, err := client.ListEvidence(ctx, *plan, *commit, *repository, *kind)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printEvidenceList(w, result.Evidence) }, nil
			}
		},
	},
	{
		name:    "show",
		summary: "Show one evidence record; --save writes a screenshot to a file",
		usage:   "antra evidence show --plan <key> <EV-n> [--save <file>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			plan := fs.String("plan", "", "plan key, such as AEP-PLAN-3 (required)")
			save := fs.String("save", "", "write the screenshot to this new file")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(*plan) == "" {
					return nil, nil, failure(CodeUsage, "--plan is required")
				}
				result, err := client.GetEvidence(ctx, *plan, args[0])
				if err != nil {
					return nil, nil, err
				}
				if *save != "" {
					if err := saveImage(*save, result.Evidence); err != nil {
						return nil, nil, err
					}
				}
				result.Evidence.Image = nil
				return result, func(w io.Writer) {
					printEvidence(w, result.Evidence)
					if *save != "" {
						fmt.Fprintf(w, "Saved the screenshot to %s\n", *save)
					}
				}, nil
			}
		},
	},
}

func evidenceKindWords() []string {
	words := make([]string, len(models.EvidenceKinds))
	for i, kind := range models.EvidenceKinds {
		words[i] = strings.ToLower(string(kind))
	}
	return words
}

// buildEvidence checks the flags of a kind and reads the files they name,
// before anything is sent: the bounds hold on the client too, and a mistake
// is reported before the connection to Antra is tried.
func buildEvidence(given map[string]bool, kind, command string, exit int, output string, duration time.Duration, file, caption, scenario, body string) (EvidenceWrite, *Error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	allowed, known := flagsOf[kind]
	switch {
	case kind == "":
		return EvidenceWrite{}, failure(CodeUsage, "--kind is required: check, screenshot or note")
	case kind == "ci":
		return EvidenceWrite{}, failure(CodeUsage, "CI evidence is read by Antra: use 'antra evidence ci --plan <key> --pr <n>'")
	case !known:
		return EvidenceWrite{}, failure(CodeUsage, "--kind must be check, screenshot or note")
	}
	for name := range given {
		if !slices.Contains(allowed, name) && !slices.Contains([]string{"plan", "kind", "json", "timeout"}, name) {
			return EvidenceWrite{}, failure(CodeUsage, fmt.Sprintf("--%s does not apply to a %s", name, kind))
		}
	}
	write := EvidenceWrite{Kind: kind}
	switch kind {
	case kindCheck:
		if strings.TrimSpace(command) == "" {
			return write, failure(CodeUsage, "--command is required: the command you ran")
		}
		if len(command) > documentapi.MaxCommandBytes {
			return write, failure(CodeInvalid, fmt.Sprintf("the command is longer than %d bytes", documentapi.MaxCommandBytes))
		}
		if !given["exit"] {
			return write, failure(CodeUsage, "--exit is required: the exit code of the command")
		}
		write.Summary, write.ExitCode, write.DurationMS = command, &exit, duration.Milliseconds()
		if output != "" {
			tail, err := readTail(output, documentapi.MaxOutputBytes)
			if err != nil {
				return write, failure(CodeUsage, "read the output file: "+err.Error())
			}
			write.Output = tail
		}
	case kindScreenshot:
		if strings.TrimSpace(file) == "" || strings.TrimSpace(caption) == "" {
			return write, failure(CodeUsage, "--file and --caption are required")
		}
		if len(caption) > documentapi.MaxCaptionBytes {
			return write, failure(CodeInvalid, fmt.Sprintf("the caption is longer than %d bytes", documentapi.MaxCaptionBytes))
		}
		image, failed := readImage(file)
		if failed != nil {
			return write, failed
		}
		write.Summary, write.Scenario, write.Image = caption, scenario, image
	case kindNote:
		if strings.TrimSpace(body) == "" {
			return write, failure(CodeUsage, "--body is required")
		}
		if len(body) > documentapi.MaxNoteBodyBytes {
			return write, failure(CodeInvalid, fmt.Sprintf("the note is longer than %d bytes", documentapi.MaxNoteBodyBytes))
		}
		write.Summary = body
	}
	return write, nil
}

// readTail reads the last limit bytes of a file; the service keeps whole
// characters.
func readTail(path string, limit int64) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	if info.Size() > limit {
		if _, err := file.Seek(info.Size()-limit, io.SeekStart); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(io.LimitReader(file, limit))
	return string(data), err
}

// readImage reads a PNG or JPEG of at most documentapi.MaxImageBytes. What
// it is comes from its first bytes, never from the file name.
func readImage(path string) ([]byte, *Error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, failure(CodeUsage, "read the image: "+err.Error())
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, failure(CodeUsage, path+" is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, documentapi.MaxImageBytes+1))
	if err != nil {
		return nil, failure(CodeUsage, "read the image: "+err.Error())
	}
	if len(data) > documentapi.MaxImageBytes {
		return nil, failure(CodeInvalid, fmt.Sprintf("the image is larger than %d MB", documentapi.MaxImageBytes>>20))
	}
	if documentapi.ImageMime(data) == "" {
		return nil, failure(CodeInvalid, "the image is not a PNG or a JPEG: "+path)
	}
	return data, nil
}

// bindToCheckout reads the commit and the dirty flag of the working
// directory's checkout, and its repository unless --repository names one.
func bindToCheckout(ctx context.Context, client *Client, plan, repository string, write *EvidenceWrite) *Error {
	dir, err := os.Getwd()
	if err != nil {
		return failure(CodeUsage, "read the working directory: "+err.Error())
	}
	here, err := readCheckout(ctx, dir)
	if err != nil {
		return asError(err)
	}
	write.Repository, write.Commit, write.Dirty = strings.TrimSpace(repository), here.Commit, here.Dirty
	if write.Repository != "" {
		return nil
	}
	document, err := client.GetDocument(ctx, plan, 0, false)
	if err != nil {
		return asError(err)
	}
	project, err := client.GetProject(ctx, document.Document.Project)
	if err != nil {
		return asError(err)
	}
	name, failed := repositoryOf(here.Root, project.Project.Repositories)
	if failed != nil {
		return failed
	}
	write.Repository = name
	return nil
}

// asError keeps an *Error as it is and wraps anything else as internal.
func asError(err error) *Error {
	var public *Error
	if errors.As(err, &public) {
		return public
	}
	return failure(CodeInternal, err.Error())
}

func saveImage(path string, evidence EvidenceView) error {
	if len(evidence.Image) == 0 {
		return failure(CodeInvalid, evidence.Key+" has no image to save")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return failure(CodeUsage, "save the image: "+err.Error())
	}
	if _, err := file.Write(evidence.Image); err != nil {
		return errors.Join(failure(CodeInternal, "save the image: "+err.Error()), file.Close())
	}
	if err := file.Close(); err != nil {
		return failure(CodeInternal, "save the image: "+err.Error())
	}
	return nil
}

func shortCommit(sha string) string {
	if len(sha) > 10 {
		return sha[:10]
	}
	return sha
}

func printRecorded(w io.Writer, e EvidenceView) {
	where := ""
	if e.Repository != "" {
		where = " at " + e.Repository + "@" + shortCommit(e.Commit)
		if e.Dirty {
			where += " (uncommitted changes)"
		}
	}
	fmt.Fprintf(w, "Recorded %s (%s) for %s%s: %s\n", e.Key, strings.ToLower(e.Kind), e.Plan, where, oneLine(e.Summary))
}

func printEvidenceList(w io.Writer, items []EvidenceView) {
	if len(items) == 0 {
		fmt.Fprintln(w, "No evidence.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "KEY\tKIND\tREPOSITORY\tCOMMIT\tBY\tSUMMARY")
	for _, e := range items {
		commit := dash(shortCommit(e.Commit))
		if e.Dirty {
			commit += "*"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%s\n", e.Key, strings.ToLower(e.Kind), dash(e.Repository), commit, e.RecordedBy+" ("+e.Role+")", oneLine(e.Summary))
	}
	_ = table.Flush()
}

func printEvidence(w io.Writer, e EvidenceView) {
	fmt.Fprintf(w, "%s  %s · %s · recorded by %s (%s, %s) at %s\n", e.Key, e.Plan, strings.ToLower(e.Kind), e.RecordedBy, e.Role, strings.ToLower(e.Provenance), e.CreatedAt.Format(time.RFC3339))
	if e.Repository != "" {
		dirty := ""
		if e.Dirty {
			dirty = " (the working tree had uncommitted changes)"
		}
		fmt.Fprintf(w, "  repository %s at %s%s\n", e.Repository, e.Commit, dirty)
	}
	fmt.Fprintf(w, "  %s\n", e.Summary)
	if e.Detail.ExitCode != nil {
		fmt.Fprintf(w, "  exit code %d", *e.Detail.ExitCode)
		if e.Detail.DurationMS > 0 {
			fmt.Fprintf(w, ", took %s", (time.Duration(e.Detail.DurationMS) * time.Millisecond).String())
		}
		fmt.Fprintln(w)
	}
	if e.Detail.Scenario != "" {
		fmt.Fprintf(w, "  scenario: %s\n", e.Detail.Scenario)
	}
	if e.Detail.PRNumber > 0 {
		fmt.Fprintf(w, "  pull request #%d %s\n", e.Detail.PRNumber, e.Detail.PRURL)
	}
	for _, check := range e.Detail.Checks {
		fmt.Fprintf(w, "  - %s %s: %s\n", dash(check.Workflow), check.Name, strings.ToLower(check.Conclusion+" "+check.Status))
	}
	if e.HasImage {
		fmt.Fprintf(w, "  image %s, sha256 %s (--save <file> writes it)\n", e.ImageMime, e.ImageSHA256)
	}
	if e.Output != "" {
		fmt.Fprintf(w, "\n%s\n", strings.TrimRight(e.Output, "\n"))
	}
}

// AddEvidence records a check or a note, or a screenshot on its own route.
func (c *Client) AddEvidence(ctx context.Context, plan string, req EvidenceWrite) (EvidenceResult, error) {
	path := documentPath(plan) + "/evidence"
	if req.Kind == kindScreenshot {
		path += "/screenshot"
	}
	var result EvidenceResult
	err := c.do(ctx, http.MethodPost, path, nil, req, &result)
	return result, err
}

// AddCIEvidence asks Antra to read a pull request's checks.
func (c *Client) AddCIEvidence(ctx context.Context, plan string, req CIRequest) (EvidenceResult, error) {
	var result EvidenceResult
	err := c.do(ctx, http.MethodPost, documentPath(plan)+"/evidence/ci", nil, req, &result)
	return result, err
}

// ListEvidence lists a plan's evidence.
func (c *Client) ListEvidence(ctx context.Context, plan, commit, repository, kind string) (EvidenceListResult, error) {
	query := url.Values{}
	for name, value := range map[string]string{"commit": commit, "repository": repository, "kind": kind} {
		if value != "" {
			query.Set(name, value)
		}
	}
	var result EvidenceListResult
	err := c.do(ctx, http.MethodGet, documentPath(plan)+"/evidence", query, nil, &result)
	return result, err
}

// GetEvidence reads one record with its image.
func (c *Client) GetEvidence(ctx context.Context, plan, key string) (EvidenceResult, error) {
	var result EvidenceResult
	err := c.do(ctx, http.MethodGet, documentPath(plan)+"/evidence/"+url.PathEscape(strings.TrimSpace(key)), nil, nil, &result)
	return result, err
}

func (s *Server) ci() (CI, *Error) {
	if s.sources.CI == nil {
		return nil, notReady()
	}
	ci, err := s.sources.CI()
	if err != nil || ci == nil {
		return nil, notReady()
	}
	return ci, nil
}

// evidenceError keeps the reason of a refused record, which the agent needs
// to correct it; a missing record is not a missing document.
func evidenceError(err error) *Error {
	if errors.Is(err, erp.NotFound) {
		return failure(CodeNotFound, "evidence was not found")
	}
	return reasonError(err, "document")
}

// loadPlan resolves the plan of the request path: the grant covers its
// project, and it is a plan, not another document.
func (s *Server) loadPlan(ctx context.Context, c *call) (Documents, documentapi.Document, *Error) {
	documents, plan, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return nil, documentapi.Document{}, failed
	}
	if plan.Type != models.DocumentTypePlan {
		return nil, documentapi.Document{}, failure(CodeInvalid, plan.Key+" is not a plan; evidence belongs to a plan")
	}
	return documents, plan, nil
}

// recorder is the agent of the grant when it is active. Evidence is written
// in its name and its role, never in a name the request gives.
func (s *Server) recorder(ctx context.Context, c *call) (teamapi.Agent, *Error) {
	records, failed := s.records()
	if failed != nil {
		return teamapi.Agent{}, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return teamapi.Agent{}, failed
	}
	for _, agent := range agents {
		if agent.ID == c.scope.AgentID && agent.Status == models.AgentStatusActive {
			return agent, nil
		}
	}
	return teamapi.Agent{}, failure(CodeForbidden, "only an active agent may record evidence")
}

func (s *Server) listEvidence(ctx context.Context, c *call) (any, *Error) {
	evidence, plan, failed := s.loadPlan(ctx, c)
	if failed != nil {
		return nil, failed
	}
	query := c.request.URL.Query()
	filter := documentapi.EvidenceFilter{Commit: strings.TrimSpace(query.Get("commit")), Repository: strings.TrimSpace(query.Get("repository"))}
	if kind := strings.ToUpper(strings.TrimSpace(query.Get("kind"))); kind != "" {
		if !slices.Contains(models.EvidenceKinds, models.EvidenceKind(kind)) {
			return nil, failure(CodeInvalid, "kind must be one of "+strings.Join(evidenceKindWords(), ", "))
		}
		filter.Kind = models.EvidenceKind(kind)
	}
	found, err := evidence.Evidence(ctx, plan.ID, filter)
	if err != nil {
		return nil, evidenceError(err)
	}
	result := EvidenceListResult{Evidence: make([]EvidenceView, 0, len(found))}
	for _, item := range found {
		result.Evidence = append(result.Evidence, evidenceView(item, false))
	}
	return result, nil
}

func (s *Server) getEvidence(ctx context.Context, c *call) (any, *Error) {
	evidence, plan, failed := s.loadPlan(ctx, c)
	if failed != nil {
		return nil, failed
	}
	item, err := evidence.EvidenceItem(ctx, plan.ID, c.request.PathValue("key"))
	if err != nil {
		return nil, evidenceError(err)
	}
	return EvidenceResult{Evidence: evidenceView(item, true)}, nil
}

// addEvidence records a check or a note. The screenshot route has its own
// request limit and goes through addScreenshot.
func (s *Server) addEvidence(ctx context.Context, c *call) (any, *Error) {
	return s.record(ctx, c, "")
}

func (s *Server) addScreenshot(ctx context.Context, c *call) (any, *Error) {
	return s.record(ctx, c, kindScreenshot)
}

// record validates the request body for its route and appends the record.
func (s *Server) record(ctx context.Context, c *call, route string) (any, *Error) {
	var req EvidenceWrite
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	evidence, plan, failed := s.loadPlan(ctx, c)
	if failed != nil {
		return nil, failed
	}
	agent, failed := s.recorder(ctx, c)
	if failed != nil {
		return nil, failed
	}
	kind := models.EvidenceKind(strings.ToUpper(strings.TrimSpace(req.Kind)))
	if route == kindScreenshot {
		kind = models.EvidenceScreenshot
	}
	if kind != models.EvidenceCheck && kind != models.EvidenceScreenshot && kind != models.EvidenceNote {
		return nil, failure(CodeInvalid, "kind must be check, screenshot or note; CI is read by Antra")
	}
	if kind == models.EvidenceScreenshot && route != kindScreenshot {
		return nil, failure(CodeInvalid, "a screenshot goes to the screenshot route")
	}
	if kind != models.EvidenceScreenshot && len(req.Image) > 0 {
		return nil, failure(CodeInvalid, "only a screenshot carries an image")
	}
	add := documentapi.AddEvidence{
		PlanID:     plan.ID,
		Kind:       kind,
		Provenance: models.ProvenanceAgent,
		RecordedBy: agent.Username,
		Role:       agent.Role.Name,
		Repository: req.Repository,
		CommitSHA:  strings.ToLower(strings.TrimSpace(req.Commit)),
		Dirty:      req.Dirty,
		Summary:    req.Summary,
		Output:     req.Output,
		Image:      req.Image,
		Detail:     models.EvidenceDetail{ExitCode: req.ExitCode, DurationMS: req.DurationMS, Scenario: req.Scenario},
	}
	item, err := evidence.AddEvidence(ctx, add)
	if err != nil {
		return nil, evidenceError(err)
	}
	return EvidenceResult{Evidence: evidenceView(item, false)}, nil
}

// addCI reads the pull request's checks on the server and records them with
// Antra as the recorder. The request names no commit: the head the provider
// reports is the commit the checks ran on.
func (s *Server) addCI(ctx context.Context, c *call) (any, *Error) {
	var req CIRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if req.PR <= 0 {
		return nil, failure(CodeInvalid, "a pull request number is required")
	}
	evidence, plan, failed := s.loadPlan(ctx, c)
	if failed != nil {
		return nil, failed
	}
	agent, failed := s.recorder(ctx, c)
	if failed != nil {
		return nil, failed
	}
	ci, failed := s.ci()
	if failed != nil {
		return nil, failed
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	projects, err := records.Projects(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	var repositories []models.Repository
	for _, project := range projects {
		if project.ID == plan.ProjectID {
			repositories = project.Repositories
		}
	}
	local, github, failed := githubRepository(ctx, ci, repositories, req.Repository)
	if failed != nil {
		return nil, failed
	}
	read, err := ci.Checks(ctx, github, req.PR)
	if err != nil {
		if ctx.Err() != nil {
			return nil, serviceError(ctx.Err())
		}
		s.log.Error(err, "read pull request checks", "plan", plan.Key, "pull_request", req.PR)
		return nil, failure(CodeInternal, fmt.Sprintf("GitHub did not return pull request #%d of %s; check the number and that gh is signed in", req.PR, github))
	}
	detail := models.EvidenceDetail{PRNumber: read.Number, PRURL: read.URL, Checks: make([]models.EvidenceCheckResult, len(read.Checks))}
	for i, check := range read.Checks {
		detail.Checks[i] = models.EvidenceCheckResult{
			Name:       check.Name,
			Workflow:   check.Workflow,
			Status:     check.Status,
			Conclusion: check.Conclusion,
			URL:        check.URL,
		}
	}
	item, err := evidence.AddEvidence(ctx, documentapi.AddEvidence{
		PlanID:     plan.ID,
		Kind:       models.EvidenceCI,
		Provenance: models.ProvenanceAntra,
		RecordedBy: models.AntraRecorder,
		Role:       agent.Role.Name,
		Repository: local.Name,
		CommitSHA:  strings.ToLower(read.Head),
		Summary:    fmt.Sprintf("PR #%d: %s", read.Number, deliveryapi.CountChecks(read.Checks)),
		Detail:     detail,
	})
	if err != nil {
		return nil, evidenceError(err)
	}
	return EvidenceResult{Evidence: evidenceView(item, false)}, nil
}

// githubRepository picks the project repository to read CI for and its
// GitHub name: the one --repository names or, without it, the only
// repository of the project whose remote is on GitHub.
func githubRepository(ctx context.Context, ci CI, repositories []models.Repository, name string) (models.Repository, deliveryapi.HostedRepository, *Error) {
	name = strings.TrimSpace(name)
	var matches []models.Repository
	var names []string
	for _, repository := range repositories {
		names = append(names, repository.Name)
		if name == "" || strings.EqualFold(repository.Name, name) {
			matches = append(matches, repository)
		}
	}
	if name != "" && len(matches) == 0 {
		return models.Repository{}, deliveryapi.HostedRepository{}, failure(CodeInvalid, fmt.Sprintf("repository %q is not linked to the project; it links %s", name, strings.Join(names, ", ")))
	}
	var found []models.Repository
	var hosted []deliveryapi.HostedRepository
	for _, repository := range matches {
		github, err := ci.Remote(ctx, repository.LocalPath)
		if err != nil {
			if ctx.Err() != nil {
				return models.Repository{}, deliveryapi.HostedRepository{}, serviceError(ctx.Err())
			}
			continue
		}
		found, hosted = append(found, repository), append(hosted, github)
	}
	switch {
	case len(found) == 1:
		return found[0], hosted[0], nil
	case len(found) == 0 && name != "":
		return models.Repository{}, deliveryapi.HostedRepository{}, failure(CodeInvalid, fmt.Sprintf("repository %s has no GitHub remote", name))
	case len(found) == 0:
		return models.Repository{}, deliveryapi.HostedRepository{}, failure(CodeInvalid, "no repository of the project has a GitHub remote")
	}
	hostedNames := make([]string, len(found))
	for i, repository := range found {
		hostedNames[i] = repository.Name
	}
	return models.Repository{}, deliveryapi.HostedRepository{}, failure(CodeInvalid, "name the repository with --repository: "+strings.Join(hostedNames, ", "))
}

func evidenceView(item documentapi.Evidence, withImage bool) EvidenceView {
	view := EvidenceView{
		Key:         item.Key,
		Plan:        item.Plan,
		Kind:        string(item.Kind),
		Provenance:  string(item.Provenance),
		RecordedBy:  item.RecordedBy,
		Role:        item.Role,
		Repository:  item.Repository,
		Commit:      item.CommitSHA,
		Dirty:       item.Dirty,
		Summary:     item.Summary,
		Detail:      item.Detail,
		Output:      item.Output,
		HasImage:    item.HasImage,
		ImageMime:   item.ImageMime,
		ImageSHA256: item.ImageSHA256,
		CreatedAt:   item.CreatedAt,
	}
	if withImage {
		view.Image = item.Image
	}
	return view
}
