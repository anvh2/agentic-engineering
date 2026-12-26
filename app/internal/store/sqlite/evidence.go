package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// evidenceColumns selects a record without its image bytes.
const evidenceColumns = `e.id, e.uid, e.project_id, e.document_id, e.number, e.kind, e.provenance, e.recorded_by, e.role,
	e.repository_id, e.commit_sha, e.dirty, e.summary, e.detail, e.output, e.image_mime, e.image_sha256, e.created_at,
	d.key AS plan, coalesce(r.name, '') AS repository, (e.image_mime <> '') AS has_image`

const evidenceFrom = `FROM evidence e JOIN documents d ON d.id = e.document_id LEFT JOIN repositories r ON r.id = e.repository_id`

// EvidenceKey is the key of a record within its plan, such as EV-3.
func EvidenceKey(number int64) string { return fmt.Sprintf("EV-%d", number) }

// AddEvidence appends a record to a plan. The number is the next one of the
// plan, read and written in one transaction, so concurrent writers never
// share a number. The plan and the repository are checked again against the
// database: a plan of another project or a repository the project does not
// link is refused as missing.
func (s *Store) AddEvidence(ctx context.Context, record api.EvidenceRecord, uid string) (api.Evidence, error) {
	var number int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var plan models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(record.PlanID).One(&plan); err != nil {
			return missing(err)
		}
		if plan.Type != models.DocumentTypePlan || plan.ProjectID != record.ProjectID {
			return store.ErrMissing
		}
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(number), 0) + 1 FROM evidence WHERE document_id = ?`, plan.ID).Scan(&number); err != nil {
			return err
		}
		row := models.Evidence{
			UID: uid, ProjectID: plan.ProjectID, DocumentID: plan.ID, Number: number, Kind: record.Kind, Provenance: record.Provenance,
			RecordedBy: record.RecordedBy, Role: record.Role, CommitSHA: record.CommitSHA, Dirty: record.Dirty, Summary: record.Summary,
			Detail: record.Detail, Output: record.Output, ImageMime: record.ImageMime, ImageSHA256: record.ImageSHA256, CreatedAt: time.Now().UTC(),
		}
		if record.RepositoryID > 0 {
			repository := record.RepositoryID
			row.RepositoryID = &repository
		}
		if len(record.Image) > 0 {
			row.Image = record.Image
		}
		return row.Create(db.WithContext(ctx))
	})
	if err != nil {
		return api.Evidence{}, err
	}
	return s.EvidenceItem(ctx, record.PlanID, number)
}

// Evidence lists a plan's records oldest first, without image bytes. A commit
// filter matches the start of the commit hash.
func (s *Store) Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error) {
	statement := `SELECT ` + evidenceColumns + ` ` + evidenceFrom + ` WHERE e.document_id = ?`
	args := []any{plan}
	if filter.Commit != "" {
		statement += ` AND substr(e.commit_sha, 1, length(?)) = ?`
		commit := strings.ToLower(filter.Commit)
		args = append(args, commit, commit)
	}
	if filter.Repository != "" {
		statement += ` AND r.name = ? COLLATE NOCASE`
		args = append(args, filter.Repository)
	}
	if filter.Kind != "" {
		statement += ` AND e.kind = ?`
		args = append(args, filter.Kind)
	}
	statement += ` ORDER BY e.number`
	result := []api.Evidence{}
	if err := s.orm.WithContext(ctx).Raw(statement, args...).Scan(&result).Error; err != nil {
		return nil, err
	}
	for i := range result {
		result[i].Key = EvidenceKey(result[i].Number)
	}
	return result, nil
}

// EvidenceItem reads one record of a plan with its image bytes.
func (s *Store) EvidenceItem(ctx context.Context, plan, number int64) (api.Evidence, error) {
	var found []api.Evidence
	if err := s.orm.WithContext(ctx).Raw(`SELECT `+evidenceColumns+` `+evidenceFrom+` WHERE e.document_id = ? AND e.number = ?`, plan, number).Scan(&found).Error; err != nil {
		return api.Evidence{}, err
	}
	if len(found) == 0 {
		return api.Evidence{}, store.ErrMissing
	}
	item := found[0]
	item.Key = EvidenceKey(item.Number)
	if item.HasImage {
		var image []byte
		if err := s.db.QueryRowContext(ctx, `SELECT image FROM evidence WHERE id = ?`, item.ID).Scan(&image); err != nil {
			return api.Evidence{}, missing(err)
		}
		item.Image = image
	}
	return item, nil
}
