package desktop

import (
	"context"
	"errors"
	"reflect"
	"testing"

	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// recordedObjectives keeps the latest request and who made it.
type recordedObjectives struct {
	ObjectiveService
	request any
	by      objectiveapi.By
	actor   models.Actor
}

func (r *recordedObjectives) record(ctx context.Context, request any, by objectiveapi.By) {
	r.request, r.by, r.actor = request, by, models.ActorFrom(ctx)
}

func (r *recordedObjectives) Create(ctx context.Context, create objectiveapi.Create) (objectiveapi.Objective, error) {
	r.record(ctx, create, create.By)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) Update(ctx context.Context, update objectiveapi.Update) (objectiveapi.Objective, error) {
	r.record(ctx, *update.Scope, update.By)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) Approve(ctx context.Context, approve objectiveapi.Approve, by objectiveapi.By) (objectiveapi.Objective, error) {
	r.record(ctx, approve, by)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) Accept(ctx context.Context, accept objectiveapi.Accept, by objectiveapi.By) (objectiveapi.Objective, error) {
	r.record(ctx, accept, by)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) Orchestrate(ctx context.Context, _ int64, state models.Orchestration, by objectiveapi.By) (objectiveapi.Objective, error) {
	r.record(ctx, state, by)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) SetFollowUps(ctx context.Context, _ int64, state models.FollowUps, by objectiveapi.By) (objectiveapi.Objective, error) {
	r.record(ctx, state, by)
	return objectiveapi.Objective{}, nil
}

func (r *recordedObjectives) Group(ctx context.Context, group objectiveapi.Group) error {
	r.record(ctx, group.ObjectiveID, group.By)
	return nil
}

func (r *recordedObjectives) Attach(ctx context.Context, attach objectiveapi.Attach) error {
	r.record(ctx, attach.Move, attach.By)
	return nil
}

func (r *recordedObjectives) SetConversation(ctx context.Context, set objectiveapi.SetConversation) (objectiveapi.Objective, error) {
	r.record(ctx, set.AgentID, set.By)
	return objectiveapi.Objective{}, nil
}

func TestTheDesktopChangesObjectivesAsTheOwner(t *testing.T) {
	session := &Session{}
	service := &recordedObjectives{}
	objectives := NewProjectObjectives(session, func() (ObjectiveService, error) { return service, nil })
	if _, err := objectives.GetObjective(1); err == nil {
		t.Fatal("a call before the session started succeeded")
	}
	session.Set(context.Background())
	approve := objectiveapi.Approve{ObjectiveID: 1, Version: 4, Documents: []objectiveapi.DocumentRevision{{DocumentID: 7, Revision: 2}}}
	accept := objectiveapi.Accept{ObjectiveID: 1, Report: objectiveapi.DocumentRevision{DocumentID: 9, Revision: 1}, Note: "good"}
	created := objectiveapi.Create{
		ProjectID:   2,
		Title:       "Retry",
		Description: "why",
		Scope:       "client",
		By:          byOwner,
	}
	for _, tt := range []struct {
		name string
		call func() error
		want any
	}{
		{name: "create", want: created, call: func() error { _, err := objectives.CreateObjective(2, "Retry", "why", "client"); return err }},
		{name: "update", want: "server", call: func() error { _, err := objectives.UpdateObjective(1, 4, "Retry", "why", "server"); return err }},
		{name: "approve", want: approve, call: func() error { _, err := objectives.ApproveObjective(approve); return err }},
		{name: "accept", want: accept, call: func() error { _, err := objectives.AcceptObjective(accept); return err }},
		{name: "stop", want: models.OrchestrationStopped, call: func() error { _, err := objectives.OrchestrateObjective(1, "stopped"); return err }},
		{name: "follow-ups", want: models.FollowUpsOff, call: func() error { _, err := objectives.SetObjectiveFollowUps(1, "off"); return err }},
		{name: "group an issue", want: int64(3), call: func() error { return objectives.SetIssueObjective(5, 3) }},
		{name: "move a document", want: true, call: func() error { return objectives.SetDocumentObjective(7, 3) }},
		{name: "conversation", want: int64(6), call: func() error { _, err := objectives.SetObjectiveConversation(1, 4, 0, 6); return err }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.call(); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(service.request, tt.want) || service.by != byOwner || service.actor != models.ActorHuman {
				t.Fatalf("request = %+v by %+v as %s, want %+v by the Owner", service.request, service.by, service.actor, tt.want)
			}
		})
	}
	notReady := NewProjectObjectives(session, func() (ObjectiveService, error) { return nil, erp.NotReady })
	if _, err := notReady.GetObjective(1); !errors.Is(err, erp.NotReady) {
		t.Fatalf("before the runtime is ready err = %v", err)
	}
}
