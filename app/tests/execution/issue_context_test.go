package execution_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const (
	limitsText = "Ten results by default."
	listHeader = "Context listed for this issue"
)

// approvedDocument writes a document with one section and approves it.
func approvedDocument(t *testing.T, f *execfixture.Fixture, projectID int64, title, content string, approve bool) string {
	t.Helper()
	ctx := context.Background()
	id, err := f.DB.CreateDocument(ctx, documentapi.Create{
		ProjectID: projectID,
		Type:      models.DocumentTypeDecision,
		Title:     title,
		Content:   content,
		Author:    documentapi.Author{Name: "lead", Actor: models.ActorRuntime},
	}, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if approve {
		if err := f.DB.ApproveDocumentRevision(ctx, id, 1, documentapi.OwnerAuthor); err != nil {
			t.Fatal(err)
		}
	}
	document, err := f.DB.Document(ctx, id, 1)
	if err != nil {
		t.Fatal(err)
	}
	return document.Key
}

// listContext gives the fixture's issue a manifest, as the CLI does.
func listContext(t *testing.T, f *execfixture.Fixture, entries ...models.ContextEntry) {
	t.Helper()
	manifest, err := f.Memory.Resolve(context.Background(), f.Project, models.ContextManifest{Version: models.ContextManifestVersion, Entries: entries})
	if err != nil {
		t.Fatal(err)
	}
	assign(t, f, func(issue *models.Issue) { issue.Scope.Context = &manifest })
}

func documentEntry(ref, reason string, required bool) models.ContextEntry {
	return models.ContextEntry{Kind: models.ContextKindDocument, Ref: ref, Reason: reason, Required: required}
}

// contextTool calls one of the two tools as the agent of a turn.
func contextTool(ctx context.Context, spec agent.TurnSpec, name string, arguments map[string]any) (string, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "agentmock", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             spec.MCPURL,
		HTTPClient:           &http.Client{Transport: bearerToken(spec.Token)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return "", err
	}
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: arguments})
	if err = errors.Join(err, session.Close()); err != nil {
		return "", err
	}
	content, ok := result.Content[0].(*sdk.TextContent)
	if !ok {
		return "", fmt.Errorf("%s returned %T", name, result.Content[0])
	}
	if result.IsError {
		return "", errors.New(content.Text)
	}
	return content.Text, nil
}

// reading lets a mocked turn read references before its own work.
func reading(response agentmock.Response, refs ...string) agentmock.Response {
	work := response.Do
	response.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		for _, ref := range refs {
			if _, err := contextTool(ctx, spec, "read_context", map[string]any{"ref": ref}); err != nil {
				return err
			}
		}
		return work(ctx, spec)
	}
	return response
}

func TestBothDutiesFindProjectContextOnEveryHarness(t *testing.T) {
	for _, harness := range []models.Harness{models.HarnessClaude, models.HarnessCodex} {
		t.Run(string(harness), func(t *testing.T) {
			f := execfixture.New(t, execfixture.Options{MCP: true, AssigneeHarness: harness, ReviewerHarness: harness})
			limits := approvedDocument(t, f, f.Project, "Search limits", "# Search limits\n\n## Results\n\n"+limitsText, true)
			errorsKey := approvedDocument(t, f, f.Project, "Error codes", "Use the shared codes.", true)
			approvedDocument(t, f, f.Project, "Results draft", "Twenty results by default.", false)
			foreign := approvedDocument(t, f, f.AddProject(t, "OTH", nil, map[string]string{"a.txt": "a"}).Project, "Results elsewhere", "Fifty results by default.", true)
			listContext(t, f, documentEntry(limits+"#2", "The limits", true), documentEntry(errorsKey, "The codes", true))

			// Codex names its session itself; Claude is given one.
			own := func(id string, response agentmock.Response) agentmock.Response {
				if harness == models.HarnessClaude {
					return response
				}
				return inSession(id, response)
			}
			assignee := own("assignee", f.Implement(change))
			assignee.Result.FinalText = "Bounded the search.\nCONTEXT: " + errorsKey + "@r1: no new error is returned."
			work := assignee.Do
			var token agent.TurnSpec
			assignee.Do = func(ctx context.Context, spec agent.TurnSpec) error {
				token = spec
				body, err := contextTool(ctx, spec, "search_context", map[string]any{"query": "results default"})
				if err != nil {
					return err
				}
				var found memoryapi.FoundAnswer
				if err := json.Unmarshal([]byte(body), &found); err != nil {
					return err
				}
				if len(found.Approved) != 1 || found.Approved[0].Ref != limits+"@r1#2" || len(found.Drafts) != 0 || found.Matches.Drafts != 1 {
					t.Errorf("found = %s", body)
				}
				// The CLI asks the same service, so it gives the same answer.
				direct, err := f.Memory.Search(ctx, memoryapi.Search{ProjectID: f.Project, Text: "results default"})
				if err != nil || !slices.Equal(direct.Approved, found.Approved) || direct.Matches != found.Matches {
					t.Errorf("the service finds %+v, %v", direct, err)
				}
				text, err := contextTool(ctx, spec, "read_context", map[string]any{"ref": found.Approved[0].Ref})
				if err != nil || !strings.Contains(text, limitsText) {
					t.Errorf("read = %s, %v", text, err)
				}
				if text, err := contextTool(ctx, spec, "read_context", map[string]any{"ref": foreign}); err == nil || !strings.Contains(err.Error(), "not found") {
					t.Errorf("another project's text = %s, %v", text, err)
				}
				return work(ctx, spec)
			}
			f.AssigneeAdapter().Queue(assignee)
			f.ReviewerAdapter().Queue(reading(own("reviewer", f.Review(models.ReviewVerdictApproved, verification(), nil)), limits+"#2"))
			f.Start(t)
			view := f.Wait(t, models.ExecutionPhaseInReview)

			specs := append(slices.Clone(f.AssigneeAdapter().Specs()), f.ReviewerAdapter().Specs()...)
			for _, spec := range specs[:2] {
				requireContains(t, spec.Prompt, listHeader, "- "+limits+"@r1#2 (approved, required): The limits", errorsKey+"@r1 (approved, required)")
				if strings.Contains(spec.Prompt, limitsText) {
					t.Errorf("the prompt holds the text itself: %s", spec.Prompt)
				}
			}
			contents := strings.Join(f.Contents(t, f.IssueID), "\n")
			requireContains(t, contents,
				"Required context the assignee was not supplied:\n- "+errorsKey+"@r1: no new error is returned.",
				"Required context the reviewer was not supplied:\n- "+errorsKey+"@r1: no explanation given")
			if strings.Contains(contents, "not supplied:\n- "+limits) {
				t.Errorf("a text that was read counts as missing: %s", contents)
			}
			turns, err := f.DB.Turns(context.Background(), view.ID, 10)
			if err != nil || len(turns) != 2 {
				t.Fatalf("turns = %d, %v", len(turns), err)
			}
			taken := turns[1].Metadata.Context
			if taken == nil || len(taken.Calls) != 3 || taken.Calls[0].Action != models.ContextActionSearch || taken.Calls[0].Items[0].Supplied != 0 ||
				taken.Calls[1].Items[0].Supplied == 0 || taken.Calls[2].Note != "not_found" {
				t.Fatalf("the assignee's record = %+v", taken)
			}
			if text, err := contextTool(context.Background(), token, "search_context", map[string]any{"query": "results"}); err == nil {
				t.Fatalf("a finished turn's credential still works: %s", text)
			}
		})
	}
}

func TestAnIssueWithoutAListIsPromptedAsBefore(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	for _, spec := range append(slices.Clone(f.AssigneeAdapter().Specs()), f.ReviewerAdapter().Specs()...) {
		if strings.Contains(spec.Prompt, listHeader) || strings.Contains(spec.Prompt, "CONTEXT:") {
			t.Fatalf("prompt = %s", spec.Prompt)
		}
	}
	if contents := strings.Join(f.Contents(t, f.IssueID), "\n"); strings.Contains(contents, "Required context") {
		t.Fatalf("messages = %s", contents)
	}
}

// What a session is told about the issue's context depends on what it holds.
// No case sends the text of anything an earlier session read.
func TestEachContinuationIsToldWhatItsSessionLacks(t *testing.T) {
	const earlier = "supplied to the earlier session, not to this one"
	type world struct {
		f                 *execfixture.Fixture
		first, other, new string
	}
	start := func(t *testing.T, w world, req executionapi.StartRequest) {
		t.Helper()
		req.IssueID = w.f.IssueID
		if _, err := w.f.Service.Start(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	relist := func(t *testing.T, w world) { listContext(t, w.f, documentEntry(w.new, "Replaces the first", true)) }
	cases := []struct {
		name   string
		resume func(t *testing.T, w world)
		wants  func(w world) []string
		not    func(w world) []string
	}{
		{
			name:   "retry in the same session",
			resume: func(t *testing.T, w world) { start(t, w, executionapi.StartRequest{}) },
			not:    func(w world) []string { return []string{w.first, w.other, "context listed"} },
		},
		{
			name: "retry in a new session keeps the list of the start",
			resume: func(t *testing.T, w world) {
				relist(t, w)
				w.f.SetVersion("9.0.0 (Claude Code)")
				start(t, w, executionapi.StartRequest{})
			},
			wants: func(w world) []string {
				return []string{listHeader, w.first + "@r1 (approved, required, " + earlier + ")", "Also supplied to the earlier session", "- " + w.other + "@r1"}
			},
			not: func(w world) []string { return []string{w.new} },
		},
		{
			name: "another agent takes over with the current list",
			resume: func(t *testing.T, w world) {
				relist(t, w)
				second := hire(t, w.f, w.f.Assignee, "Second Dev", "seconddev", models.HarnessClaude)
				assign(t, w.f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
				start(t, w, executionapi.StartRequest{Continue: true})
			},
			wants: func(w world) []string {
				return []string{listHeader, w.new + "@r1 (approved, required)", "Also supplied to the earlier session", "- " + w.first + "@r1", "- " + w.other + "@r1"}
			},
		},
		{
			name: "the same session in a new execution is told the changes",
			resume: func(t *testing.T, w world) {
				relist(t, w)
				start(t, w, executionapi.StartRequest{Continue: true})
			},
			wants: func(w world) []string {
				return []string{"The context listed for this issue changed", w.new + "@r1 (approved, required): Replaces the first", "No longer listed: " + w.first + "@r1"}
			},
			not: func(w world) []string { return []string{listHeader, w.other, earlier} },
		},
		{
			name:   "the same session in a new execution without changes",
			resume: func(t *testing.T, w world) { start(t, w, executionapi.StartRequest{Continue: true}) },
			not:    func(w world) []string { return []string{w.first, w.other, "context listed"} },
		},
		{
			name: "a fresh start carries nothing over",
			resume: func(t *testing.T, w world) {
				relist(t, w)
				start(t, w, executionapi.StartRequest{Fresh: true})
			},
			wants: func(w world) []string { return []string{listHeader, w.new + "@r1 (approved, required)"} },
			not:   func(w world) []string { return []string{w.first, w.other, "earlier session"} },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := world{f: execfixture.New(t, execfixture.Options{MCP: true})}
			w.f.SetVersion("2.1.0 (Claude Code)")
			w.first = approvedDocument(t, w.f, w.f.Project, "First", limitsText, true)
			w.other = approvedDocument(t, w.f, w.f.Project, "Other", limitsText, true)
			w.new = approvedDocument(t, w.f, w.f.Project, "New", limitsText, true)
			listContext(t, w.f, documentEntry(w.first, "The first", true))
			w.f.AssigneeAdapter().Queue(reading(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError), w.first, w.other))
			w.f.Start(t)
			w.f.Wait(t, models.ExecutionPhaseFailed)

			w.f.AssigneeAdapter().Queue(w.f.Implement(change))
			w.f.ReviewerAdapter().Queue(w.f.Review(models.ReviewVerdictApproved, verification(), nil))
			tc.resume(t, w)
			w.f.Wait(t, models.ExecutionPhaseInReview)
			prompt := w.f.AssigneeAdapter().Specs()[1].Prompt
			if tc.wants != nil {
				requireContains(t, prompt, tc.wants(w)...)
			}
			if tc.not != nil {
				for _, unwanted := range tc.not(w) {
					if strings.Contains(prompt, unwanted) {
						t.Errorf("the prompt names %q:\n%s", unwanted, prompt)
					}
				}
			}
			if strings.Contains(prompt, limitsText) {
				t.Errorf("the prompt repeats a text:\n%s", prompt)
			}
			// The reviewer never had a session here, and no text of its own.
			if review := w.f.ReviewerAdapter().Specs()[0].Prompt; !strings.Contains(review, listHeader) || strings.Contains(review, "Also supplied") {
				t.Errorf("the first review was told:\n%s", review)
			}
		})
	}
}

// Work that depends on an issue starts before the Owner accepts it, so what
// that issue reported has to be found then, and by its objective only.
func TestAnAgentFindsTheReviewedOutcomesOfItsObjective(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{MCP: true})
	by := objectiveapi.By{Name: "Owner", Actor: models.ActorHuman}
	objective, err := f.DB.CreateObjective(t.Context(), objectiveapi.Create{ProjectID: f.Project, Title: "Transfers", By: by}, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	dependent, unrelated := f.AddIssue(t, f.Project, "DEP"), f.AddIssue(t, f.Project, "ALONE")
	for _, issue := range []int64{f.IssueID, dependent} {
		if err := f.DB.GroupIssue(t.Context(), objectiveapi.Group{IssueID: issue, ObjectiveID: objective, By: by}); err != nil {
			t.Fatal(err)
		}
	}
	first := f.Implement(change)
	first.Result.FinalText = "The retry waits for the heron."
	f.AssigneeAdapter().Queue(first)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
	f.Start(t)
	reviewed := f.Wait(t, models.ExecutionPhaseInReview)

	for issue, want := range map[int64]int{dependent: 1, unrelated: 0} {
		searching := f.Implement(change)
		work := searching.Do
		searching.Do = func(ctx context.Context, spec agent.TurnSpec) error {
			body, err := contextTool(ctx, spec, "search_context", map[string]any{"query": "retry heron"})
			if err != nil {
				return err
			}
			var found memoryapi.FoundAnswer
			if err := json.Unmarshal([]byte(body), &found); err != nil {
				return err
			}
			if len(found.Outcomes) != want || found.Matches.Outcomes != want {
				t.Errorf("issue %d found %s, want %d outcomes", issue, body, want)
			}
			ref := fmt.Sprintf("%s@x%d", reviewed.IssueKey, reviewed.ID)
			text, err := contextTool(ctx, spec, "read_context", map[string]any{"ref": ref})
			if want == 1 && (err != nil || !strings.Contains(text, "heron") || !strings.Contains(text, string(memoryapi.StatusReviewed))) {
				t.Errorf("issue %d reads %s, %v", issue, text, err)
			}
			if want == 0 && err == nil {
				t.Errorf("issue %d reads an outcome of an objective it is not in: %s", issue, text)
			}
			return work(ctx, spec)
		}
		f.AssigneeAdapter().Queue(searching)
		f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), nil))
		f.StartIssue(t, issue, false)
		f.WaitIssue(t, issue, models.ExecutionPhaseInReview)
	}
}
