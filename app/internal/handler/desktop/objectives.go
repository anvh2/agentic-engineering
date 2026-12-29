package desktop

import (
	"context"
	"strings"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// ObjectiveService is the objective service the CLI and the orchestration use.
type ObjectiveService interface {
	List(ctx context.Context, query objectiveapi.Query) ([]objectiveapi.Summary, error)
	Get(ctx context.Context, id int64) (objectiveapi.Objective, error)
	Create(ctx context.Context, create objectiveapi.Create) (objectiveapi.Objective, error)
	Update(ctx context.Context, update objectiveapi.Update) (objectiveapi.Objective, error)
	Approve(ctx context.Context, approve objectiveapi.Approve, by objectiveapi.By) (objectiveapi.Objective, error)
	Accept(ctx context.Context, accept objectiveapi.Accept, by objectiveapi.By) (objectiveapi.Objective, error)
	Orchestrate(ctx context.Context, id int64, state models.Orchestration, by objectiveapi.By) (objectiveapi.Objective, error)
	Attach(ctx context.Context, attach objectiveapi.Attach) error
	Group(ctx context.Context, group objectiveapi.Group) error
	SetFollowUps(ctx context.Context, id int64, state models.FollowUps, by objectiveapi.By) (objectiveapi.Objective, error)
	FollowUp(ctx context.Context, id int64) (objectiveapi.FollowUp, error)
	DueFollowUps(ctx context.Context) ([]objectiveapi.FollowUp, error)
	SetConversation(ctx context.Context, set objectiveapi.SetConversation) (objectiveapi.Objective, error)
	ConversationOptions(ctx context.Context, id int64) (objectiveapi.ConversationOptions, error)
}

// ProjectObjectives serves the Owner's objective operations. Every change is
// the Owner's: the desktop is the only place an objective is approved or
// accepted.
type ProjectObjectives struct {
	session *Session
	ready   func() (ObjectiveService, error)
}

func NewProjectObjectives(session *Session, ready func() (ObjectiveService, error)) *ProjectObjectives {
	return &ProjectObjectives{session: session, ready: ready}
}

var byOwner = objectiveapi.By{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman}

func (o *ProjectObjectives) current() (ObjectiveService, context.Context, error) {
	ctx, err := o.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := o.ready()
	return service, models.WithActor(ctx, models.ActorHuman), err
}

func (o *ProjectObjectives) ListObjectives(projectID int64) ([]objectiveapi.Summary, error) {
	service, ctx, err := o.current()
	if err != nil {
		return nil, err
	}
	return service.List(ctx, objectiveapi.Query{ProjectID: projectID})
}

func (o *ProjectObjectives) GetObjective(id int64) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	return service.Get(ctx, id)
}

func (o *ProjectObjectives) CreateObjective(projectID int64, title, description, scope string) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	create := objectiveapi.Create{
		ProjectID:   projectID,
		Title:       title,
		Description: description,
		Scope:       scope,
		By:          byOwner,
	}
	return service.Create(ctx, create)
}

// UpdateObjective stores the Owner's edit of the objective at version.
func (o *ProjectObjectives) UpdateObjective(id, version int64, title, description, scope string) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	update := objectiveapi.Update{
		ObjectiveID: id,
		Version:     version,
		Title:       &title,
		Description: &description,
		Scope:       &scope,
		By:          byOwner,
	}
	return service.Update(ctx, update)
}

// ApproveObjective approves exactly the version and document revisions shown.
func (o *ProjectObjectives) ApproveObjective(approve objectiveapi.Approve) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	return service.Approve(ctx, approve, byOwner)
}

// AcceptObjective accepts exactly the report and reviews shown.
func (o *ProjectObjectives) AcceptObjective(accept objectiveapi.Accept) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	return service.Accept(ctx, accept, byOwner)
}

// OrchestrateObjective resumes, pauses or stops an objective's work.
func (o *ProjectObjectives) OrchestrateObjective(id int64, state string) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	return service.Orchestrate(ctx, id, models.Orchestration(strings.ToUpper(state)), byOwner)
}

// SetIssueObjective groups an issue under an objective, or makes it standalone
// when objectiveID is zero.
func (o *ProjectObjectives) SetIssueObjective(issueID, objectiveID int64) error {
	service, ctx, err := o.current()
	if err != nil {
		return err
	}
	return service.Group(ctx, objectiveapi.Group{IssueID: issueID, ObjectiveID: objectiveID, By: byOwner})
}

// SetDocumentObjective puts a document under an objective, also from another
// one, or makes it standalone when objectiveID is zero.
func (o *ProjectObjectives) SetDocumentObjective(documentID, objectiveID int64) error {
	service, ctx, err := o.current()
	if err != nil {
		return err
	}
	attach := objectiveapi.Attach{
		DocumentID:  documentID,
		ObjectiveID: objectiveID,
		Move:        true,
		By:          byOwner,
	}
	return service.Attach(ctx, attach)
}

// SetObjectiveConversation gives an objective its primary conversation: the
// existing one conversationID names, or a new one with agentID when it is zero.
func (o *ProjectObjectives) SetObjectiveConversation(id, version, conversationID, agentID int64) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	set := objectiveapi.SetConversation{
		ObjectiveID:    id,
		Version:        version,
		ConversationID: conversationID,
		AgentID:        agentID,
		By:             byOwner,
	}
	return service.SetConversation(ctx, set)
}

func (o *ProjectObjectives) ObjectiveConversationOptions(id int64) (objectiveapi.ConversationOptions, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.ConversationOptions{}, err
	}
	return service.ConversationOptions(ctx, id)
}

// SetObjectiveFollowUps turns the Lead's follow-ups on or off (ADR-024).
func (o *ProjectObjectives) SetObjectiveFollowUps(id int64, state string) (objectiveapi.Objective, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.Objective{}, err
	}
	return service.SetFollowUps(ctx, id, models.FollowUps(strings.ToUpper(state)), byOwner)
}

func (o *ProjectObjectives) ObjectiveFollowUp(id int64) (objectiveapi.FollowUp, error) {
	service, ctx, err := o.current()
	if err != nil {
		return objectiveapi.FollowUp{}, err
	}
	return service.FollowUp(ctx, id)
}

// DueFollowUps lists the running objectives whose Lead has a follow-up due;
// the desktop gives each Lead its turn.
func (o *ProjectObjectives) DueFollowUps() ([]objectiveapi.FollowUp, error) {
	service, ctx, err := o.current()
	if err != nil {
		return nil, err
	}
	return service.DueFollowUps(ctx)
}
