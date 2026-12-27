package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// ObjectiveID resolves an objective reference: its numeric id, its key such
// as AEP-OBJ-1 (case ignored) or its UID.
func (s *Store) ObjectiveID(ctx context.Context, ref string) (int64, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, store.ErrMissing
	}
	query := models.NewObjectiveQuerySet(ctx, s.orm).KeyEq(strings.ToUpper(ref))
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		query = models.NewObjectiveQuerySet(ctx, s.orm).IDEq(id)
	} else if strings.Count(ref, "-") == 4 && len(ref) == 36 {
		query = models.NewObjectiveQuerySet(ctx, s.orm).UIDEq(strings.ToLower(ref))
	}
	var objective models.Objective
	if err := query.One(&objective); err != nil {
		return 0, missing(err)
	}
	return objective.ID, nil
}

// Objectives lists one project's objectives, newest change first.
func (s *Store) Objectives(ctx context.Context, query api.Query) ([]api.Summary, error) {
	var rows []models.Objective
	if err := models.NewObjectiveQuerySet(ctx, s.orm).ProjectIDEq(query.ProjectID).OrderDescByUpdatedAt().OrderDescByID().All(&rows); err != nil {
		return nil, err
	}
	read, err := s.readObjectives(ctx, rows)
	if err != nil {
		return nil, err
	}
	result := make([]api.Summary, len(read))
	for i, objective := range read {
		result[i] = objective.Summary
	}
	return result, nil
}

// Objective reads one objective with everything that belongs to it.
func (s *Store) Objective(ctx context.Context, id int64) (api.Objective, error) {
	var row models.Objective
	if err := models.NewObjectiveQuerySet(ctx, s.orm).IDEq(id).One(&row); err != nil {
		return api.Objective{}, missing(err)
	}
	read, err := s.readObjectives(ctx, []models.Objective{row})
	if err != nil {
		return api.Objective{}, err
	}
	objective := read[0]
	if row.ConversationID == nil {
		return objective, nil
	}
	if objective.Conversation, err = s.conversationView(ctx, *row.ConversationID); err != nil {
		return api.Objective{}, err
	}
	var sharing []models.Objective
	if err := models.NewObjectiveQuerySet(ctx, s.orm).ConversationIDEq(*row.ConversationID).IDNe(id).OrderAscByID().All(&sharing); err != nil {
		return api.Objective{}, err
	}
	for _, other := range sharing {
		objective.SharedWith = append(objective.SharedWith, other.Key)
	}
	return objective, nil
}

// readObjectives joins objectives with their events, documents and issues and
// derives each one's stage.
func (s *Store) readObjectives(ctx context.Context, rows []models.Objective) ([]api.Objective, error) {
	result := make([]api.Objective, len(rows))
	if len(rows) == 0 {
		return result, nil
	}
	keys, err := s.projectKeys(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	index := make(map[int64]*api.Objective, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
		result[i] = api.Objective{
			Summary:    api.Summary{Objective: row, ProjectKey: keys[row.ProjectID]},
			SharedWith: []string{},
			Documents:  []api.Document{},
			Issues:     []api.Issue{},
			Events:     []models.ObjectiveEvent{},
			Blockers:   []string{},
		}
		index[row.ID] = &result[i]
	}
	var events []models.ObjectiveEvent
	if err := models.NewObjectiveEventQuerySet(ctx, s.orm).ObjectiveIDIn(ids...).OrderAscByID().All(&events); err != nil {
		return nil, err
	}
	for _, event := range events {
		objective := index[event.ObjectiveID]
		objective.Events = append(objective.Events, event)
		if event.Kind == models.ObjectiveEventKindApproved {
			objective.Approval, objective.ApprovalID, objective.ApprovedAt = &event, event.ID, &event.CreatedAt
			objective.Acceptance, objective.AcceptedAt = nil, nil
		}
		if event.Kind == models.ObjectiveEventKindAccepted {
			objective.Acceptance, objective.AcceptedAt = &event, &event.CreatedAt
		}
	}
	if err := s.objectiveDocuments(ctx, index, ids); err != nil {
		return nil, err
	}
	var issues []models.Issue
	if err := models.NewIssueQuerySet(ctx, s.orm).ObjectiveIDIn(ids...).OrderAscByID().All(&issues); err != nil {
		return nil, err
	}
	states, err := s.issueStates(ctx, issues)
	if err != nil {
		return nil, err
	}
	for i, state := range states {
		objective := index[*issues[i].ObjectiveID]
		objective.Issues = append(objective.Issues, state)
	}
	for i := range result {
		derive(&result[i])
	}
	return result, nil
}

// objectiveDocuments fills the documents of the objectives in index and
// compares each with the approval in force.
func (s *Store) objectiveDocuments(ctx context.Context, index map[int64]*api.Objective, ids []int64) error {
	var documents []models.Document
	if err := models.NewDocumentQuerySet(ctx, s.orm).ObjectiveIDIn(ids...).OrderAscByID().All(&documents); err != nil {
		return err
	}
	if len(documents) == 0 {
		return nil
	}
	documentIDs := make([]int64, len(documents))
	var replacedIDs []int64
	for i, document := range documents {
		documentIDs[i] = document.ID
		if document.SupersedesID != nil {
			replacedIDs = append(replacedIDs, *document.SupersedesID)
		}
	}
	replacedKeys, err := s.documentKeys(ctx, replacedIDs)
	if err != nil {
		return err
	}
	var revisions []models.DocumentRevision
	err = s.orm.WithContext(ctx).Select("document_id", "number", "content_sha256", "impact", "subject").
		Where("document_id IN ?", documentIDs).Find(&revisions).Error
	if err != nil {
		return err
	}
	for _, document := range documents {
		objective := index[*document.ObjectiveID]
		view := api.Document{
			ID:         document.ID,
			Key:        document.Key,
			Type:       document.Type,
			Title:      document.Title,
			Revision:   document.Revision,
			Supersedes: replacedKeys[pointed(document.SupersedesID)],
			Author:     document.Author,
			UpdatedAt:  document.UpdatedAt,
		}
		if objective.Approval != nil {
			for _, approved := range objective.Approval.Metadata.Documents {
				if approved.DocumentID == document.ID {
					view.ApprovedRevision = approved.Revision
				}
			}
		}
		for _, revision := range revisions {
			if revision.DocumentID != document.ID {
				continue
			}
			if revision.Number == document.Revision {
				view.ContentSHA256, view.Verdict = revision.ContentSHA256, revision.Subject.Verdict
			}
			if view.ApprovedRevision > 0 && revision.Number > view.ApprovedRevision && revision.Impact == models.ImpactMaterial {
				view.Material = true
			}
		}
		if document.Type == models.DocumentTypePlan {
			objective.Plan = document.Key
		}
		objective.Documents = append(objective.Documents, view)
	}
	return nil
}

// derive computes the stage, the progress and what still blocks acceptance.
func derive(objective *api.Objective) {
	started, finished := false, true
	for _, issue := range objective.Issues {
		if !issue.Planned {
			continue
		}
		objective.Progress.Total++
		done := issue.Status == models.IssueStatusDone
		if done {
			objective.Progress.Done++
		}
		if !done && issue.Reviewed {
			objective.Progress.Reviewed++
			if issue.Integrated {
				objective.Progress.Integrated++
			}
		}
		if active(issue.Phase) {
			objective.Progress.Active++
		}
		started = started || done || issue.ExecutionID != 0
		if !done && !issue.Reviewed {
			finished = false
			objective.Blockers = append(objective.Blockers, issue.Key+" is not finished and reviewed")
		}
	}
	finished = finished && objective.Progress.Total > 0
	objective.Stage = api.StageDraft
	if objective.Approval == nil {
		objective.Blockers = []string{"the objective is not approved"}
		return
	}
	objective.ChangePending = objective.Scope != objective.Approval.Metadata.Scope ||
		slices.ContainsFunc(objective.Documents, func(document api.Document) bool { return document.Material })
	if objective.Acceptance != nil {
		objective.Stage, objective.Blockers = api.StageAccepted, []string{}
		return
	}
	objective.Stage = api.StageApproved
	if started {
		objective.Stage = api.StageInProgress
	}
	if finished {
		objective.Stage = api.StageDeliveryReview
	}
	if objective.Progress.Total == 0 {
		objective.Blockers = append(objective.Blockers, "it has no planned issues")
	}
	if objective.ChangePending {
		objective.Blockers = append(objective.Blockers, "a material change awaits approval")
	}
	report, found := objective.Report()
	if !found {
		objective.Blockers = append(objective.Blockers, "it has no delivery report")
	}
	if found && report.Verdict != models.VerdictReady && report.Verdict != models.VerdictLimitations {
		objective.Blockers = append(objective.Blockers, report.Key+" does not say the delivery is ready")
	}
	objective.Ready = len(objective.Blockers) == 0
}

func active(phase models.ExecutionPhase) bool {
	return phase == models.ExecutionPhasePreparing || phase == models.ExecutionPhaseRunning ||
		phase == models.ExecutionPhaseStopping || phase == models.ExecutionPhaseAccepting
}

// issueStates describes issues with their current execution, integration and
// unmet dependencies, which may belong to other objectives.
func (s *Store) issueStates(ctx context.Context, issues []models.Issue) ([]api.Issue, error) {
	known := make(map[int64]models.Issue, len(issues))
	var needed []int64
	for _, issue := range issues {
		known[issue.ID] = issue
	}
	for _, issue := range issues {
		for _, id := range issue.DependsOn {
			if _, ok := known[id]; !ok {
				needed = append(needed, id)
			}
		}
	}
	all := slices.Clone(issues)
	if len(needed) > 0 {
		var dependencies []models.Issue
		if err := models.NewIssueQuerySet(ctx, s.orm).IDIn(unique(needed)...).All(&dependencies); err != nil {
			return nil, err
		}
		all = append(all, dependencies...)
	}
	views := make(map[int64]api.Issue, len(all))
	ids := make([]int64, len(all))
	for i, issue := range all {
		ids[i] = issue.ID
		view := api.Issue{
			ID:         issue.ID,
			Key:        issue.Key,
			Title:      issue.Title,
			Status:     issue.Status,
			AssigneeID: issue.AssigneeID,
			ReviewerID: issue.ReviewerID,
			Planned:    issue.ApprovalID != nil,
			DependsOn:  []string{},
			Waiting:    []string{},
			Integrated: issue.Status == models.IssueStatusDone,
		}
		if issue.ObjectiveID != nil {
			view.ObjectiveID = *issue.ObjectiveID
		}
		views[issue.ID] = view
	}
	if err := s.currentWork(ctx, ids, views); err != nil {
		return nil, err
	}
	result := make([]api.Issue, len(issues))
	for i, issue := range issues {
		view := views[issue.ID]
		for _, id := range issue.DependsOn {
			dependency, ok := views[id]
			if !ok {
				continue
			}
			view.DependsOn = append(view.DependsOn, dependency.Key)
			if !dependency.Released() {
				view.Waiting = append(view.Waiting, dependency.Key)
			}
		}
		result[i] = view
	}
	return result, nil
}

// currentWork adds the latest execution of each issue to views, and whether
// Antra found its reviewed change in a branch. The integration must name the
// very snapshot that was reviewed.
func (s *Store) currentWork(ctx context.Context, ids []int64, views map[int64]api.Issue) error {
	if len(ids) == 0 {
		return nil
	}
	var executions []models.Execution
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM executions WHERE id IN (SELECT max(id) FROM executions WHERE issue_id IN ? GROUP BY issue_id)`, ids).Find(&executions).Error
	if err != nil {
		return err
	}
	for _, execution := range executions {
		view := views[execution.IssueID]
		view.ExecutionID, view.Phase, view.Cause = execution.ID, execution.Phase, execution.Metadata.Cause
		view.Verdict, view.Review = execution.Metadata.Verdict, execution.Metadata.ApprovedReview
		approved := execution.Metadata.Verdict == models.ReviewVerdictApproved
		view.Reviewed = approved && execution.Phase == models.ExecutionPhaseInReview
		integrated := approved
		for _, repository := range execution.Metadata.Repositories {
			integrated = integrated && repository.Integrated()
			if len(repository.Files) > 0 && repository.Integrated() {
				view.Commits = append(view.Commits, repository.Integration.Commit)
			}
		}
		view.Integrated = view.Integrated || integrated
		views[execution.IssueID] = view
	}
	return nil
}

// IssueState reads one issue as its objective sees it, with the issues it
// depends on.
func (s *Store) IssueState(ctx context.Context, id int64) (api.Issue, []api.Issue, error) {
	var issue models.Issue
	if err := models.NewIssueQuerySet(ctx, s.orm).IDEq(id).One(&issue); err != nil {
		return api.Issue{}, nil, missing(err)
	}
	related := []models.Issue{issue}
	if len(issue.DependsOn) > 0 {
		var dependencies []models.Issue
		if err := models.NewIssueQuerySet(ctx, s.orm).IDIn(issue.DependsOn...).OrderAscByID().All(&dependencies); err != nil {
			return api.Issue{}, nil, err
		}
		related = append(related, dependencies...)
	}
	states, err := s.issueStates(ctx, related)
	if err != nil {
		return api.Issue{}, nil, err
	}
	return states[0], states[1:], nil
}

// RunningObjectives lists the objectives whose orchestration runs.
func (s *Store) RunningObjectives(ctx context.Context) ([]models.Objective, error) {
	var objectives []models.Objective
	err := models.NewObjectiveQuerySet(ctx, s.orm).OrchestrationEq(models.OrchestrationRunning).OrderAscByID().All(&objectives)
	return objectives, err
}

// AffectedObjectives lists the running and paused objectives a change of the
// issue concerns: its own, and every one with an issue that waits for it.
func (s *Store) AffectedObjectives(ctx context.Context, issueID int64) ([]int64, error) {
	var ids []int64
	err := s.orm.WithContext(ctx).Raw(`SELECT DISTINCT o.id FROM objectives o JOIN issues i ON i.objective_id = o.id
		WHERE o.orchestration IN ('RUNNING', 'PAUSED')
			AND (i.id = ? OR EXISTS (SELECT 1 FROM json_each(i.depends_on) d WHERE d.value = ?)) ORDER BY o.id`, issueID, issueID).Scan(&ids).Error
	return ids, err
}

// CreateObjective stores a new objective. The key takes the next number of
// the project. A conversation that already belongs to another objective is
// left to it, and the new one gets its own with the same Lead.
func (s *Store) CreateObjective(ctx context.Context, create api.Create, uid string) (int64, error) {
	var created int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		objective, err := newObjective(ctx, tx, create, uid)
		created = objective.ID
		return err
	})
	return created, err
}

// newObjective is CreateObjective within the caller's transaction.
func newObjective(ctx context.Context, tx *sql.Tx, create api.Create, uid string) (models.Objective, error) {
	db := bind(tx)
	var project models.Project
	if err := models.NewProjectQuerySet(ctx, db).IDEq(create.ProjectID).One(&project); err != nil {
		return models.Objective{}, missing(err)
	}
	prefix := project.Key + "-OBJ-"
	var number int64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(max(cast(substr(key, length(?) + 1) AS INTEGER)), 0) + 1
		FROM objectives WHERE substr(key, 1, length(?)) = ?`, prefix, prefix, prefix).Scan(&number)
	if err != nil {
		return models.Objective{}, err
	}
	now := time.Now().UTC()
	// Follow-ups start on: they run only while the objective does, which needs
	// the Owner's approval, and the Owner can turn them off at any time.
	objective := models.Objective{
		UID:           uid,
		Key:           fmt.Sprintf("%s%d", prefix, number),
		ProjectID:     project.ID,
		Title:         create.Title,
		Description:   create.Description,
		Scope:         create.Scope,
		Orchestration: models.OrchestrationIdle,
		FollowUps:     models.FollowUpsOn,
		Author:        create.By.Name,
		Version:       1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if create.By.ConversationID > 0 {
		conversation, err := primaryConversation(ctx, db, objective, create.By.ConversationID, now)
		if err != nil {
			return models.Objective{}, err
		}
		objective.ConversationID = &conversation
	}
	if err := objective.Create(db.WithContext(ctx)); err != nil {
		return models.Objective{}, err
	}
	metadata := models.ObjectiveEventMetadata{Title: objective.Title}
	return objective, recordEvent(ctx, db, objective.ID, models.ObjectiveEventKindCreated, create.By, metadata, now)
}

// recordEvent appends to the objective's history.
func recordEvent(ctx context.Context, db *gorm.DB, objective int64, kind models.ObjectiveEventKind, by api.By, metadata models.ObjectiveEventMetadata, now time.Time) error {
	metadata.Reason, metadata.ConversationID = by.Reason, by.ConversationID
	event := models.ObjectiveEvent{
		ObjectiveID: objective,
		Kind:        kind,
		Actor:       by.Actor,
		Author:      by.Name,
		Metadata:    metadata,
		CreatedAt:   now,
	}
	return event.Create(db.WithContext(ctx))
}

// changeObjective reads an objective, lets change set its new fields and
// writes them with the event it returns, in one transaction. A nil event
// changes nothing. version is the one the caller saw; zero takes the current.
func (s *Store) changeObjective(ctx context.Context, id, version int64, by api.By, kind models.ObjectiveEventKind,
	change func(tx *sql.Tx, db *gorm.DB, objective *models.Objective, now time.Time) (*models.ObjectiveEventMetadata, error)) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var objective models.Objective
		if err := models.NewObjectiveQuerySet(ctx, db).IDEq(id).One(&objective); err != nil {
			return missing(err)
		}
		if version != 0 && version != objective.Version {
			return store.ErrStale
		}
		now, seen := time.Now().UTC(), objective.Version
		metadata, err := change(tx, db, &objective, now)
		if err != nil || metadata == nil {
			return err
		}
		objective.Version, objective.UpdatedAt = seen+1, now
		result := db.WithContext(ctx).Model(&objective).Where("version = ?", seen).
			Select("title", "description", "scope", "orchestration", "follow_ups", "conversation_id", "version", "updated_at").Updates(&objective)
		if err := singleUpdate(result.RowsAffected, result.Error); err != nil {
			return err
		}
		return recordEvent(ctx, db, id, kind, by, *metadata, now)
	})
}

// UpdateObjective changes the objective's own text.
func (s *Store) UpdateObjective(ctx context.Context, update api.Update) error {
	return s.changeObjective(ctx, update.ObjectiveID, update.Version, update.By, models.ObjectiveEventKindUpdated,
		func(_ *sql.Tx, _ *gorm.DB, objective *models.Objective, _ time.Time) (*models.ObjectiveEventMetadata, error) {
			before := *objective
			for _, field := range []struct {
				target *string
				value  *string
			}{{&objective.Title, update.Title}, {&objective.Description, update.Description}, {&objective.Scope, update.Scope}} {
				if field.value != nil {
					*field.target = *field.value
				}
			}
			if before.Title == objective.Title && before.Description == objective.Description && before.Scope == objective.Scope {
				return nil, nil
			}
			return &models.ObjectiveEventMetadata{Title: objective.Title, Description: objective.Description, Scope: objective.Scope}, nil
		})
}

// ApproveObjective records the Owner's approval of exactly the documents and
// revisions named, and lets Antra start the planned issues. Everything is
// approved or nothing: a change since the Owner saw it is store.ErrStale.
func (s *Store) ApproveObjective(ctx context.Context, approve api.Approve, by api.By) error {
	return s.changeObjective(ctx, approve.ObjectiveID, approve.Version, by, models.ObjectiveEventKindApproved,
		func(_ *sql.Tx, db *gorm.DB, objective *models.Objective, now time.Time) (*models.ObjectiveEventMetadata, error) {
			var documents []models.Document
			if err := models.NewDocumentQuerySet(ctx, db).ObjectiveIDEq(objective.ID).OrderAscByID().All(&documents); err != nil {
				return nil, err
			}
			documents = slices.DeleteFunc(documents, func(document models.Document) bool { return !api.Approvable(document.Type) })
			if len(documents) != len(approve.Documents) {
				return nil, store.ErrStale
			}
			if !slices.ContainsFunc(documents, func(document models.Document) bool { return document.Type == models.DocumentTypePlan }) {
				return nil, store.ErrPlanMissing
			}
			snapshot := models.ObjectiveEventMetadata{Title: objective.Title, Description: objective.Description, Scope: objective.Scope}
			for _, document := range documents {
				if !slices.Contains(approve.Documents, api.DocumentRevision{DocumentID: document.ID, Revision: document.Revision}) {
					return nil, store.ErrStale
				}
				approved, err := approveRevision(ctx, db, document, by.Name, now)
				if err != nil {
					return nil, err
				}
				snapshot.Documents = append(snapshot.Documents, approved)
			}
			// Approval starts the objective or resumes one paused for the
			// change; one the Owner stopped stays stopped until resumed.
			if objective.Orchestration.CanTransit(models.OrchestrationRunning) && objective.Orchestration != models.OrchestrationStopped {
				objective.Orchestration = models.OrchestrationRunning
			}
			snapshot.Orchestration = objective.Orchestration
			return &snapshot, nil
		})
}

// approveRevision marks a document's latest revision approved, once.
func approveRevision(ctx context.Context, db *gorm.DB, document models.Document, by string, now time.Time) (models.ApprovedDocument, error) {
	var revision models.DocumentRevision
	if err := models.NewDocumentRevisionQuerySet(ctx, db).DocumentIDEq(document.ID).NumberEq(document.Revision).One(&revision); err != nil {
		return models.ApprovedDocument{}, missing(err)
	}
	approved := models.ApprovedDocument{
		DocumentID:    document.ID,
		Key:           document.Key,
		Type:          document.Type,
		Title:         revision.Title,
		Revision:      revision.Number,
		ContentSHA256: revision.ContentSHA256,
	}
	if revision.ApprovedAt == nil {
		approval := models.NewDocumentRevisionQuerySet(ctx, db).IDEq(revision.ID).GetUpdater().SetApprovedAt(&now).SetApprovedBy(by)
		if err := singleUpdate(approval.UpdateNum()); err != nil {
			return approved, err
		}
	}
	if document.ApprovedRevision == document.Revision {
		return approved, nil
	}
	updated := models.NewDocumentQuerySet(ctx, db).IDEq(document.ID).VersionEq(document.Version).GetUpdater().
		SetApprovedRevision(document.Revision).SetVersion(document.Version + 1).SetUpdatedAt(now)
	if err := singleUpdate(updated.UpdateNum()); err != nil {
		return approved, err
	}
	return approved, indexDocument(ctx, db, document.ID)
}

// AcceptObjective records the Owner's acceptance once every planned issue is
// done, and ends the orchestration. The report must still be at the revision
// accepted. Accepting an accepted objective changes nothing.
func (s *Store) AcceptObjective(ctx context.Context, id int64, report api.DocumentRevision, issues []models.AcceptedIssue, by api.By) error {
	return s.changeObjective(ctx, id, 0, by, models.ObjectiveEventKindAccepted,
		func(tx *sql.Tx, db *gorm.DB, objective *models.Objective, _ time.Time) (*models.ObjectiveEventMetadata, error) {
			var latest string
			err := tx.QueryRowContext(ctx, `SELECT coalesce((SELECT kind FROM objective_events
				WHERE objective_id = ? AND kind IN ('APPROVED', 'ACCEPTED') ORDER BY id DESC LIMIT 1), '')`, id).Scan(&latest)
			if err != nil {
				return nil, err
			}
			if latest == string(models.ObjectiveEventKindAccepted) {
				return nil, nil
			}
			var unfinished int
			err = tx.QueryRowContext(ctx, `SELECT count(*) FROM issues WHERE objective_id = ? AND approval_id IS NOT NULL AND status <> 'DONE'`, id).Scan(&unfinished)
			if err != nil {
				return nil, err
			}
			var document models.Document
			if err := models.NewDocumentQuerySet(ctx, db).IDEq(report.DocumentID).ObjectiveIDEq(id).One(&document); err != nil {
				return nil, missing(err)
			}
			if latest == "" || unfinished > 0 || document.Revision != report.Revision {
				return nil, store.ErrStale
			}
			var revision models.DocumentRevision
			if err := models.NewDocumentRevisionQuerySet(ctx, db).DocumentIDEq(document.ID).NumberEq(document.Revision).One(&revision); err != nil {
				return nil, missing(err)
			}
			objective.Orchestration = models.OrchestrationIdle
			return &models.ObjectiveEventMetadata{Orchestration: objective.Orchestration, Issues: issues, Report: &models.ApprovedDocument{
				DocumentID:    document.ID,
				Key:           document.Key,
				Type:          document.Type,
				Title:         revision.Title,
				Revision:      revision.Number,
				ContentSHA256: revision.ContentSHA256,
			}}, nil
		})
}

// SetOrchestration changes whether Antra starts the objective's ready issues.
// Only an approved objective may run.
func (s *Store) SetOrchestration(ctx context.Context, id, version int64, state models.Orchestration, by api.By) error {
	return s.changeObjective(ctx, id, version, by, models.ObjectiveEventKindUpdated,
		func(tx *sql.Tx, _ *gorm.DB, objective *models.Objective, _ time.Time) (*models.ObjectiveEventMetadata, error) {
			if objective.Orchestration == state {
				return nil, nil
			}
			approved, err := approvalOf(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if approved == 0 || !objective.Orchestration.CanTransit(state) {
				return nil, store.ErrStale
			}
			objective.Orchestration = state
			return &models.ObjectiveEventMetadata{Orchestration: state}, nil
		})
}

// SetFollowUps records whether Antra gives the objective's Lead follow-ups.
func (s *Store) SetFollowUps(ctx context.Context, id int64, state models.FollowUps, by api.By) error {
	return s.changeObjective(ctx, id, 0, by, models.ObjectiveEventKindUpdated,
		func(_ *sql.Tx, _ *gorm.DB, objective *models.Objective, _ time.Time) (*models.ObjectiveEventMetadata, error) {
			if objective.FollowUps == state {
				return nil, nil
			}
			if !objective.FollowUps.CanTransit(state) {
				return nil, store.ErrStale
			}
			objective.FollowUps = state
			return &models.ObjectiveEventMetadata{FollowUps: state}, nil
		})
}

// approvalOf returns the id of the approval in force, zero without one.
func approvalOf(ctx context.Context, tx *sql.Tx, objective int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM objective_events WHERE objective_id = ? AND kind = 'APPROVED'`, objective).Scan(&id)
	return id, err
}

// conversationView describes one conversation; a deleted one is empty.
func (s *Store) conversationView(ctx context.Context, id int64) (documentapi.Conversation, error) {
	found, err := s.linkedConversations(ctx, []models.DocumentLink{{TargetID: id}})
	if err != nil {
		return documentapi.Conversation{}, err
	}
	return found[id], nil
}
