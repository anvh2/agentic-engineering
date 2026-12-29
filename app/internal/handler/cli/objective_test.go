package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// goals is an in-memory objective service. It records what the CLI asked for;
// the rules themselves are tested with the real service.
type goals struct {
	mu         sync.Mutex
	objectives []objectiveapi.Objective
	followUps  map[int64]objectiveapi.FollowUp
	created    []objectiveapi.Create
	updated    []objectiveapi.Update
	planned    []objectiveapi.PlanIssue
	grouped    []objectiveapi.Group
	attached   []objectiveapi.Attach
	controls   []objectiveapi.By
	accepted   []objectiveapi.Accept
	acceptedBy []objectiveapi.By
	// gate refuses every start; pending is the dependency a start waits for
	// until it is reviewed.
	gate     error
	pending  string
	reviewed bool
}

func (g *goals) add(project int64, title string) int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := int64(len(g.objectives) + 1)
	row := models.Objective{
		ID:            id,
		Key:           fmt.Sprintf("AEP-OBJ-%d", id),
		ProjectID:     project,
		Title:         title,
		Orchestration: models.OrchestrationIdle,
		FollowUps:     models.FollowUpsOn,
		Version:       1,
	}
	g.objectives = append(g.objectives, objectiveapi.Objective{Summary: objectiveapi.Summary{Objective: row, ProjectKey: "AEP", Stage: objectiveapi.StageDraft}})
	return id
}

// join puts a new document under its objective, and gives a plan without one
// its own. It returns the objective's key.
func (g *goals) join(create documentapi.Create, id int64, key string) string {
	objective := create.ObjectiveID
	if objective == 0 && create.Type != models.DocumentTypePlan {
		return ""
	}
	if objective == 0 {
		objective = g.add(create.ProjectID, create.Title)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	target := &g.objectives[objective-1]
	target.Documents = append(target.Documents, objectiveapi.Document{
		ID:       id,
		Key:      key,
		Type:     create.Type,
		Title:    create.Title,
		Revision: 1,
	})
	if create.Type == models.DocumentTypePlan {
		target.Plan = key
	}
	return target.Key
}

func (g *goals) approve(id int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	target := &g.objectives[id-1]
	target.Approval, target.ApprovalID, target.Stage, target.Orchestration = &models.ObjectiveEvent{ID: 5}, 5, objectiveapi.StageApproved, models.OrchestrationRunning
	for i := range target.Documents {
		target.Documents[i].ApprovedRevision = target.Documents[i].Revision
	}
}

func (g *goals) change(id int64, change func(*objectiveapi.Objective)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change(&g.objectives[id-1])
}

func (g *goals) List(_ context.Context, query objectiveapi.Query) ([]objectiveapi.Summary, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []objectiveapi.Summary
	for _, objective := range g.objectives {
		if objective.ProjectID == query.ProjectID {
			out = append(out, objective.Summary)
		}
	}
	return out, nil
}

func (g *goals) Resolve(_ context.Context, ref string) (int64, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, objective := range g.objectives {
		if strings.EqualFold(objective.Key, ref) || fmt.Sprint(objective.ID) == ref {
			return objective.ID, nil
		}
	}
	return 0, erp.NotFound
}

func (g *goals) Get(_ context.Context, id int64) (objectiveapi.Objective, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if id < 1 || id > int64(len(g.objectives)) {
		return objectiveapi.Objective{}, erp.NotFound
	}
	return g.objectives[id-1], nil
}

func (g *goals) Create(ctx context.Context, create objectiveapi.Create) (objectiveapi.Objective, error) {
	id := g.add(create.ProjectID, create.Title)
	g.mu.Lock()
	g.created = append(g.created, create)
	g.mu.Unlock()
	return g.Get(ctx, id)
}

func (g *goals) Update(ctx context.Context, update objectiveapi.Update) (objectiveapi.Objective, error) {
	current, err := g.Get(ctx, update.ObjectiveID)
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	if update.Version != current.Version {
		return objectiveapi.Objective{}, erp.Conflictf("%s changed since you read it", current.Key)
	}
	g.mu.Lock()
	g.updated = append(g.updated, update)
	g.objectives[update.ObjectiveID-1].Version++
	g.mu.Unlock()
	return g.Get(ctx, update.ObjectiveID)
}

func (g *goals) Attach(_ context.Context, attach objectiveapi.Attach) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.attached = append(g.attached, attach)
	return nil
}

func (g *goals) Group(_ context.Context, group objectiveapi.Group) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.grouped = append(g.grouped, group)
	return nil
}

func (g *goals) PlanIssue(_ context.Context, plan objectiveapi.PlanIssue) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.planned = append(g.planned, plan)
	return nil
}

func (g *goals) Orchestrate(ctx context.Context, id int64, state models.Orchestration, by objectiveapi.By) (objectiveapi.Objective, error) {
	g.mu.Lock()
	g.controls = append(g.controls, by)
	g.objectives[id-1].Orchestration = state
	g.mu.Unlock()
	return g.Get(ctx, id)
}

func (g *goals) Accept(ctx context.Context, accept objectiveapi.Accept, by objectiveapi.By) (objectiveapi.Objective, error) {
	g.mu.Lock()
	g.accepted, g.acceptedBy = append(g.accepted, accept), append(g.acceptedBy, by)
	g.objectives[accept.ObjectiveID-1].Stage = objectiveapi.StageAccepted
	g.mu.Unlock()
	return g.Get(ctx, accept.ObjectiveID)
}

func (g *goals) MayStart(context.Context, int64) error { return g.gate }

func (g *goals) MayStartAfterReview(context.Context, int64) ([]string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gate != nil {
		return nil, g.gate
	}
	if g.pending != "" && !g.reviewed {
		return nil, erp.Conflictf("the issue waits for %s", g.pending)
	}
	return []string{g.pending}, nil
}

func (g *goals) FollowUp(_ context.Context, id int64) (objectiveapi.FollowUp, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if followUp, ok := g.followUps[id]; ok {
		return followUp, nil
	}
	return objectiveapi.FollowUp{ObjectiveID: id, State: models.FollowUpsOn, Cap: 12}, nil
}

func TestAnAgentReadsTheObjectivesOfItsProjectOnly(t *testing.T) {
	h := newHarness(t)
	h.goals.add(1, "Retry")
	h.goals.add(2, "Elsewhere")
	h.goals.change(1, func(o *objectiveapi.Objective) {
		o.Description, o.Scope, o.Blockers = "Why it matters.", "Client only.", []string{"it has no delivery report"}
	})
	code, stdout, stderr := h.run(t, projectAgent, "objective", "list")
	if code != 0 || !strings.Contains(stdout, "AEP-OBJ-1") || strings.Contains(stdout, "Elsewhere") {
		t.Fatalf("list = %d %q %q", code, stdout, stderr)
	}
	code, stdout, stderr = h.run(t, projectAgent, "objective", "get", "aep-obj-1", "--json")
	var result ObjectiveResult
	if err := json.Unmarshal([]byte(stdout), &result); code != 0 || err != nil {
		t.Fatalf("get = %d, %v, %q", code, err, stderr)
	}
	if got := result.Objective; got.Stage != "DRAFT" || got.Scope != "Client only." || len(got.Blockers) != 1 {
		t.Fatalf("objective = %+v", got)
	}
	for _, args := range [][]string{{"get", "AEP-OBJ-2"}, {"status", "AEP-OBJ-2"}, {"get", "AEP-OBJ-9"}} {
		if code, _, stderr := h.run(t, projectAgent, append([]string{"objective"}, args...)...); code != ExitNotFound {
			t.Errorf("objective %v = %d %q, want not found", args, code, stderr)
		}
	}
	if code, _, _ := h.run(t, projectAgent, "objective", "list", "--project", "OTH"); code != ExitUnauthorized {
		t.Errorf("listing another project = %d", code)
	}
}

// Every command that changes an objective, for a Lead and for everybody else.
func TestOnlyAnActiveLeadChangesObjectives(t *testing.T) {
	commands := map[string][]string{
		"create":     {"objective", "create", "--title", "Retry"},
		"update":     {"objective", "update", "AEP-OBJ-1", "--title", "Retry calls"},
		"link":       {"objective", "link", "AEP-OBJ-1", "AEP-1"},
		"attach":     {"objective", "attach", "AEP-OBJ-1", "AEP-DESIGN-1"},
		"pause":      {"objective", "pause", "AEP-OBJ-1"},
		"stop":       {"objective", "stop", "AEP-OBJ-1"},
		"resume":     {"objective", "resume", "AEP-OBJ-1"},
		"plan issue": {"issue", "create", "--title", "Schema", "--objective", "AEP-OBJ-1"},
	}
	for name, args := range commands {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			withLeads(h)
			h.goals.add(1, "Retry")
			if _, err := h.docs.Create(context.Background(), documentapi.Create{ProjectID: 1, Type: models.DocumentTypeDesign, Title: "Design"}); err != nil {
				t.Fatal(err)
			}
			for caller, scope := range map[string]Scope{"a Developer": projectAgent, "a retired Lead": retiredLead} {
				if code, _, stderr := h.run(t, scope, args...); code != ExitUnauthorized {
					t.Errorf("%s = %d %q, want unauthorized", caller, code, stderr)
				}
			}
			if h.goals.created != nil || h.goals.updated != nil || h.goals.planned != nil || h.goals.grouped != nil || h.goals.attached != nil || h.goals.controls != nil {
				t.Fatal("a refused command reached the service")
			}
			if code, _, stderr := h.run(t, leadChat, args...); code != 0 {
				t.Fatalf("a Lead = %d %q", code, stderr)
			}
		})
	}
}

func TestTheOwnersDecisionsHaveNoCommand(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	h.goals.add(1, "Retry")
	for _, verb := range []string{"approve", "accept", "follow-ups", "conversation"} {
		if code, _, _ := h.run(t, leadChat, "objective", verb, "AEP-OBJ-1"); code != ExitUsage {
			t.Errorf("objective %s = %d, want an unknown command", verb, code)
		}
	}
}

func TestALeadsChangesCarryItsNameReasonAndConversation(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	code, stdout, stderr := h.run(t, leadChat, "objective", "create", "--title", "Retry", "--description", "why", "--scope", "client")
	if code != 0 || !strings.Contains(stdout, "Created AEP-OBJ-1") {
		t.Fatalf("create = %d %q %q", code, stdout, stderr)
	}
	want := objectiveapi.By{Name: "alex", Actor: models.ActorRuntime, ConversationID: 42}
	if got := h.goals.created[0]; got.By != want || got.ProjectID != 1 || got.Description != "why" || got.Scope != "client" {
		t.Fatalf("the service received %+v", got)
	}
	if code, _, stderr := h.run(t, leadChat, "objective", "pause", "AEP-OBJ-1", "--reason", "the API changed"); code != 0 {
		t.Fatalf("pause = %d %q", code, stderr)
	}
	want.Reason = "the API changed"
	if got := h.goals.controls[0]; got != want {
		t.Fatalf("paused by %+v, want %+v", got, want)
	}
	if code, _, _ := h.run(t, leadChat, "objective", "update", "AEP-OBJ-1"); code != ExitUsage {
		t.Fatalf("an update that changes nothing = %d", code)
	}
	if code, _, stderr := h.run(t, leadChat, "objective", "update", "AEP-OBJ-1", "--scope", ""); code != 0 || *h.goals.updated[0].Scope != "" || h.goals.updated[0].Title != nil {
		t.Fatalf("clearing the scope = %d %q, %+v", code, stderr, h.goals.updated)
	}
	if code, _, _ := h.run(t, leadChat, "objective", "update", "AEP-OBJ-1", "--title", "x", "--version", "1"); code != ExitConflict {
		t.Fatalf("an update of an older version = %d, want a conflict", code)
	}
}

func TestAnIssueJoinsADraftAsAGroupAndApprovedWorkAsPlanned(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	id := h.goals.add(1, "Retry")
	create := func(extra ...string) (int, string) {
		t.Helper()
		code, _, stderr := h.run(t, leadChat, append([]string{"issue", "create", "--title", "Schema", "--objective", "AEP-OBJ-1"}, extra...)...)
		return code, stderr
	}
	if code, stderr := create(); code != 0 || len(h.goals.grouped) != 1 || len(h.goals.planned) != 0 {
		t.Fatalf("under a draft = %d %q, grouped %v, planned %v", code, stderr, h.goals.grouped, h.goals.planned)
	}
	if code, stderr := create("--depends-on", "AEP-1"); code != ExitConflict || !strings.Contains(stderr, "not approved") {
		t.Fatalf("dependencies under a draft = %d %q", code, stderr)
	}
	h.goals.approve(id)
	if code, stderr := create("--depends-on", "AEP-1"); code != 0 || len(h.goals.planned) != 1 || !slices.Equal(h.goals.planned[0].DependsOn, []int64{1}) {
		t.Fatalf("under an approval = %d %q, planned %+v", code, stderr, h.goals.planned)
	}
	h.goals.change(id, func(o *objectiveapi.Objective) { o.ChangePending = true })
	if code, stderr := create(); code != ExitConflict || !strings.Contains(stderr, "awaits the Owner's approval") {
		t.Fatalf("while a material change waits = %d %q", code, stderr)
	}
	now := time.Now()
	h.goals.change(id, func(o *objectiveapi.Objective) {
		o.ChangePending, o.Stage, o.AcceptedAt = false, objectiveapi.StageAccepted, &now
	})
	if code, stderr := create(); code != ExitConflict || !strings.Contains(stderr, "is accepted") {
		t.Fatalf("under an accepted objective = %d %q", code, stderr)
	}
	for _, args := range [][]string{{"--depends-on", "AEP-1"}, {"--objective", "AEP-OBJ-1", "--plan", "AEP-PLAN-1"}} {
		if code, _, _ := h.run(t, leadChat, append([]string{"issue", "create", "--title", "x"}, args...)...); code != ExitUsage {
			t.Errorf("issue create %v = %d, want a usage error", args, code)
		}
	}
}
