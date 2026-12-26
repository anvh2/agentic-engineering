package sqlite

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// AttachDocument puts a document under an objective of its project, or makes
// it standalone. Taking it from another objective needs attach.Move. A plan
// always stays with its objective, and an objective has one plan.
func (s *Store) AttachDocument(ctx context.Context, attach api.Attach) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(attach.DocumentID).One(&document); err != nil {
			return missing(err)
		}
		from := pointed(document.ObjectiveID)
		if from == attach.ObjectiveID {
			return nil
		}
		if from != 0 && !attach.Move || document.Type == models.DocumentTypePlan || document.Type == models.DocumentTypeReport {
			return store.ErrStale
		}
		now := time.Now().UTC()
		member := models.ObjectiveMember{DocumentID: document.ID, Key: document.Key}
		if err := moveMember(ctx, db, document.ProjectID, from, attach.ObjectiveID, attach.By, member, now); err != nil {
			return err
		}
		updated := db.WithContext(ctx).Model(&models.Document{}).Where("id = ? AND version = ?", document.ID, document.Version).
			Updates(map[string]any{"objective_id": reference(attach.ObjectiveID), "version": document.Version + 1, "updated_at": now})
		return singleUpdate(updated.RowsAffected, updated.Error)
	})
}

// GroupIssue puts an issue under an objective of its project, or makes it
// standalone. Leaving an objective ends the authorization its approval gave;
// joining one gives none. An issue with a running execution does not move.
func (s *Store) GroupIssue(ctx context.Context, group api.Group) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(group.IssueID).One(&issue); err != nil {
			return missing(err)
		}
		from := pointed(issue.ObjectiveID)
		if from == group.ObjectiveID {
			return nil
		}
		var running bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM executions WHERE issue_id = ? AND phase IN ('PREPARING', 'RUNNING', 'STOPPING', 'ACCEPTING'))`, issue.ID).Scan(&running)
		if err != nil {
			return err
		}
		if running {
			return store.ErrAgentBusy
		}
		now := time.Now().UTC()
		member := models.ObjectiveMember{IssueID: issue.ID, Key: issue.Key}
		if err := moveMember(ctx, db, issue.ProjectID, from, group.ObjectiveID, group.By, member, now); err != nil {
			return err
		}
		updated := db.WithContext(ctx).Model(&models.Issue{}).Where("id = ? AND version = ?", issue.ID, issue.Version).
			Updates(map[string]any{"objective_id": reference(group.ObjectiveID), "approval_id": nil, "version": issue.Version + 1, "updated_at": now})
		return singleUpdate(updated.RowsAffected, updated.Error)
	})
}

// moveMember checks the target objective and records the move on both sides.
func moveMember(ctx context.Context, db *gorm.DB, project, from, to int64, by api.By, member models.ObjectiveMember, now time.Time) error {
	metadata := models.ObjectiveEventMetadata{Member: &member}
	if from != 0 {
		if err := recordEvent(ctx, db, from, models.ObjectiveEventKindMemberRemoved, by, metadata, now); err != nil {
			return err
		}
	}
	if to == 0 {
		return nil
	}
	var target models.Objective
	if err := models.NewObjectiveQuerySet(ctx, db).IDEq(to).ProjectIDEq(project).One(&target); err != nil {
		return missing(err)
	}
	// A document that joins changes what the next approval covers, so an
	// approval prepared before it is stale.
	updated := db.WithContext(ctx).Model(&models.Objective{}).Where("id = ? AND version = ?", to, target.Version).
		Updates(map[string]any{"version": target.Version + 1, "updated_at": now})
	if err := singleUpdate(updated.RowsAffected, updated.Error); err != nil {
		return err
	}
	return recordEvent(ctx, db, to, models.ObjectiveEventKindMemberAdded, by, metadata, now)
}

// PlanIssue makes an issue part of the objective's approved work, or updates
// the dependencies of one that already is. The approval in force must cover
// the latest material change, the result must not be accepted yet, and every issue must be in the project.
func (s *Store) PlanIssue(ctx context.Context, plan api.PlanIssue) error {
	objective, err := s.Objective(ctx, plan.ObjectiveID)
	if err != nil {
		return err
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(plan.IssueID).One(&issue); err != nil {
			return missing(err)
		}
		approval, err := approvalOf(ctx, tx, plan.ObjectiveID)
		if err != nil {
			return err
		}
		owner := pointed(issue.ObjectiveID)
		if approval == 0 || approval != objective.ApprovalID || objective.Acceptance != nil || owner != 0 && owner != plan.ObjectiveID {
			return store.ErrStale
		}
		dependsOn := unique(plan.DependsOn)
		ids := unique(append([]int64{plan.IssueID}, dependsOn...))
		count, err := models.NewIssueQuerySet(ctx, db).IDIn(ids...).ProjectIDEq(objective.ProjectID).Count()
		if err != nil {
			return err
		}
		if int(count) != len(ids) {
			return store.ErrMissing
		}
		planned := owner == plan.ObjectiveID && issue.ApprovalID != nil
		if !planned && objective.ChangePending {
			return store.ErrRevisionPending
		}
		now := time.Now().UTC()
		if owner == 0 {
			metadata := models.ObjectiveEventMetadata{Member: &models.ObjectiveMember{IssueID: issue.ID, Key: issue.Key}}
			if err := recordEvent(ctx, db, plan.ObjectiveID, models.ObjectiveEventKindMemberAdded, plan.By, metadata, now); err != nil {
				return err
			}
		}
		issue.DependsOn, issue.ObjectiveID = dependsOn, &plan.ObjectiveID
		if !planned {
			issue.ApprovalID = &approval
			if err := linkPlan(ctx, db, objective, issue.ID, now); err != nil {
				return err
			}
		}
		seen := issue.Version
		issue.Version, issue.UpdatedAt = seen+1, now
		updated := db.WithContext(ctx).Model(&issue).Where("version = ?", seen).
			Select("objective_id", "approval_id", "depends_on", "version", "updated_at").Updates(&issue)
		return singleUpdate(updated.RowsAffected, updated.Error)
	})
}

// linkPlan records which approved plan revision an issue was created from.
// It is a trace for the reader; membership and authorization are the issue's.
func linkPlan(ctx context.Context, db *gorm.DB, objective api.Objective, issue int64, now time.Time) error {
	at := slices.IndexFunc(objective.Approval.Metadata.Documents, func(document models.ApprovedDocument) bool { return document.Type == models.DocumentTypePlan })
	if at < 0 {
		return nil
	}
	count, err := models.NewDocumentLinkQuerySet(ctx, db).KindEq(models.DocumentLinkIssue).TargetIDEq(issue).Count()
	if err != nil || count > 0 {
		return err
	}
	plan := objective.Approval.Metadata.Documents[at]
	link := models.DocumentLink{
		DocumentID: plan.DocumentID,
		Revision:   plan.Revision,
		Kind:       models.DocumentLinkIssue,
		TargetID:   issue,
		CreatedAt:  now,
	}
	return link.Create(db.WithContext(ctx))
}

// IssueDependencies reads the dependencies of every issue of a project, for
// the cycle check.
func (s *Store) IssueDependencies(ctx context.Context, projectID int64) (map[int64][]int64, error) {
	var issues []models.Issue
	err := s.orm.WithContext(ctx).Select("id", "depends_on").Where("project_id = ? AND depends_on <> '[]'", projectID).Find(&issues).Error
	if err != nil {
		return nil, err
	}
	edges := make(map[int64][]int64, len(issues))
	for _, issue := range issues {
		edges[issue.ID] = issue.DependsOn
	}
	return edges, nil
}

func pointed(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func reference(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}
