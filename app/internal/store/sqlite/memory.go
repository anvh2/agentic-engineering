package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/markdown"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// memoryFormat is the format of the section index. Raise it when what a
// section holds changes: the index is then rebuilt at the next start.
const memoryFormat = 2

// ensureMemory rebuilds the section index of a database whose index has
// another format, or none yet.
func ensureMemory(ctx context.Context, db *sql.DB) error {
	var format int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&format); err != nil {
		return fmt.Errorf("read the format of the section index: %w", err)
	}
	if format == memoryFormat {
		return nil
	}
	return rebuildMemory(ctx, db)
}

func rebuildMemory(ctx context.Context, db *sql.DB) error {
	return withTransaction(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM memory_sections`); err != nil {
			return fmt.Errorf("clear the section index: %w", err)
		}
		orm := bind(tx)
		var documents, executions []int64
		if err := orm.WithContext(ctx).Raw(`SELECT id FROM documents ORDER BY id`).Scan(&documents).Error; err != nil {
			return err
		}
		if err := orm.WithContext(ctx).Raw(`SELECT max(id) FROM executions WHERE phase = 'ACCEPTED' GROUP BY issue_id
			UNION ALL SELECT id FROM executions WHERE phase IN ('IN_REVIEW', 'ACCEPTING') ORDER BY 1`).Scan(&executions).Error; err != nil {
			return err
		}
		for _, id := range documents {
			if err := indexDocument(ctx, orm, id); err != nil {
				return fmt.Errorf("index document %d: %w", id, err)
			}
		}
		for _, id := range executions {
			if err := indexOutcome(ctx, orm, id); err != nil {
				return fmt.Errorf("index the outcome of execution %d: %w", id, err)
			}
		}
		_, err := tx.ExecContext(ctx, `PRAGMA user_version = `+strconv.Itoa(memoryFormat))
		return err
	})
}

// indexDocument replaces the sections of a document: those of its approved
// revision and of a newer draft. It runs in the transaction that changed it.
func indexDocument(ctx context.Context, db *gorm.DB, id int64) error {
	var document models.Document
	if err := models.NewDocumentQuerySet(ctx, db).IDEq(id).One(&document); err != nil {
		return missing(err)
	}
	if err := db.WithContext(ctx).Exec(`DELETE FROM memory_sections WHERE document_id = ?`, id).Error; err != nil {
		return err
	}
	var revisions []models.DocumentRevision
	if err := models.NewDocumentRevisionQuerySet(ctx, db).DocumentIDEq(id).NumberIn(document.ApprovedRevision, document.Revision).OrderAscByNumber().All(&revisions); err != nil {
		return err
	}
	for _, revision := range revisions {
		row := memorySection{DocumentID: &document.ID, Revision: revision.Number}
		if err := indexSections(ctx, db, row, revision.Title, revision.Content, markdown.Sections(revision.Content)); err != nil {
			return err
		}
	}
	return nil
}

// indexOutcome stores the outcome of an execution that is accepted, or passed
// its review and waits for the Owner. An accepted one replaces every outcome
// of the issue, a reviewed one only those that were not accepted. It runs in
// the transaction that settles the execution. When that later goes on, its
// phase alone takes the reviewed outcome out of every search.
func indexOutcome(ctx context.Context, db *gorm.DB, executionID int64) error {
	var execution models.Execution
	if err := models.NewExecutionQuerySet(ctx, db).IDEq(executionID).One(&execution); err != nil {
		return missing(err)
	}
	accepted := execution.Phase == models.ExecutionPhaseAccepted
	const clean = `DELETE FROM memory_sections WHERE execution_id IN (SELECT id FROM executions WHERE issue_id = ? AND (? OR phase <> 'ACCEPTED'))`
	if err := db.WithContext(ctx).Exec(clean, execution.IssueID, accepted).Error; err != nil {
		return err
	}
	if !accepted && execution.Metadata.ApprovedReview == "" {
		return nil
	}
	content, sections, err := outcomeText(ctx, db, execution)
	if err != nil {
		return err
	}
	return indexSections(ctx, db, memorySection{ExecutionID: &execution.ID}, execution.Metadata.Request.Title, content, sections)
}

// outcomeText is what an execution reported: the objective as it was
// executed, the last handoff and the approving review. The sections are fixed
// here, so a heading an agent wrote cannot pass for one of them.
func outcomeText(ctx context.Context, db *gorm.DB, execution models.Execution) (string, []markdown.Section, error) {
	handoff := execution.Metadata.Submission
	var last models.Message
	err := missing(models.NewMessageQuerySet(ctx, db).ExecutionIDEq(execution.ID).TypeEq(models.MessageTypeHandoff).OrderDescByID().Limit(1).One(&last))
	if err != nil && !errors.Is(err, store.ErrMissing) {
		return "", nil, err
	}
	if err == nil {
		handoff = last.Content
	}
	// An execution without a recorded approving review names none.
	reviewID, err := strconv.ParseInt(execution.Metadata.ApprovedReview, 10, 64)
	if err != nil {
		reviewID = 0
	}
	var review models.Message
	err = missing(models.NewMessageQuerySet(ctx, db).IDEq(reviewID).ExecutionIDEq(execution.ID).One(&review))
	if err != nil && !errors.Is(err, store.ErrMissing) {
		return "", nil, err
	}
	var text strings.Builder
	var sections []markdown.Section
	for _, part := range []struct{ heading, body string }{
		{"Objective", execution.Metadata.Request.Description},
		{"Handoff", handoff},
		{"Approving review", review.Content},
	} {
		start := text.Len()
		fmt.Fprintf(&text, "## %s\n\n%s\n\n", part.heading, strings.TrimSpace(part.body))
		sections = append(sections, markdown.Section{
			Number: len(sections) + 1,
			Level:  2,
			Path:   part.heading,
			Start:  start,
			End:    text.Len(),
		})
	}
	return text.String(), sections, nil
}

// memorySection is the source of a row of memory_sections.
type memorySection struct {
	DocumentID  *int64
	Revision    int64
	ExecutionID *int64
}

func indexSections(ctx context.Context, db *gorm.DB, row memorySection, title, content string, sections []markdown.Section) error {
	for _, section := range sections {
		var id int64
		err := db.WithContext(ctx).Raw(`INSERT INTO memory_sections(document_id, revision, execution_id, number, bytes)
			VALUES (?, ?, ?, ?, ?) RETURNING id`, row.DocumentID, row.Revision, row.ExecutionID, section.Number, section.End-section.Start).Scan(&id).Error
		if err != nil {
			return err
		}
		err = db.WithContext(ctx).Exec(`INSERT INTO memory_text(rowid, title, heading, body) VALUES (?, ?, ?, ?)`,
			id, title, section.Path, content[section.Start:section.End]).Error
		if err != nil {
			return err
		}
	}
	return nil
}

// sourceStatus is the authority of a document's revision. An approved
// document that replaced this one takes all of its revisions out of force.
func sourceStatus(revision, approved, latest int64, superseded bool) api.Status {
	switch {
	case superseded:
		return api.StatusSuperseded
	case revision == approved:
		return api.StatusApproved
	case revision == latest && revision > approved:
		return api.StatusDraft
	default:
		return api.StatusHistorical
	}
}

// matchExpression turns user text into an FTS5 query: each word quoted, so it
// is never query syntax, and matched as a prefix. It is empty when the text
// holds no word.
func matchExpression(text, operator string) string {
	var words []string
	for word := range strings.FieldsFuncSeq(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		if strings.ContainsFunc(word, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			words = append(words, `"`+strings.ReplaceAll(word, `"`, `""`)+`"*`)
		}
	}
	return strings.Join(words, operator)
}

const (
	// supersededSQL tells whether the document d was replaced by an approved
	// one.
	supersededSQL = `EXISTS (SELECT 1 FROM documents n WHERE n.supersedes_id = d.id AND n.approved_revision > 0)`
	// memorySourceSQL joins a section with its source. The project is the
	// source's own, so an issue that moves takes its outcome along.
	memorySourceSQL = ` FROM memory_text JOIN memory_sections s ON s.id = memory_text.rowid
		LEFT JOIN documents d ON d.id = s.document_id
		LEFT JOIN executions e ON e.id = s.execution_id
		LEFT JOIN issues i ON i.id = e.issue_id `
	// visibleOutcomeSQL holds for the outcome of an execution e of an issue i
	// that a reader may see: an accepted one, or a reviewed one of an
	// objective of the reader. Its arguments are those of readerArgs.
	visibleOutcomeSQL = `(e.phase = 'ACCEPTED' OR e.phase IN ('IN_REVIEW', 'ACCEPTING') AND i.objective_id IN (
		SELECT objective_id FROM issues WHERE id = ? UNION SELECT id FROM objectives WHERE conversation_id = ?))`
)

func readerArgs(reader api.Reader) []any { return []any{reader.IssueID, reader.ConversationID} }

// outcomeStatus is the authority of an outcome a reader may see.
func outcomeStatus(phase models.ExecutionPhase) api.Status {
	if phase == models.ExecutionPhaseAccepted {
		return api.StatusOutcome
	}
	return api.StatusReviewed
}

// SearchMemory finds sections of one project by their words: those that hold
// every word or, when the groups asked for have none, those that hold any.
func (s *Store) SearchMemory(ctx context.Context, search api.Search) (api.Matched, error) {
	var result api.Matched
	every, some := matchExpression(search.Text, " AND "), matchExpression(search.Text, " OR ")
	if every == "" {
		return result, nil
	}
	ids, total, err := s.matchMemory(ctx, search, every)
	if err != nil {
		return result, err
	}
	if len(ids) == 0 && some != every {
		ids, total, err = s.matchMemory(ctx, search, some)
		if err != nil {
			return result, err
		}
		result.AnyWord = len(ids) > 0
	}
	result.Total = total
	result.Matches, err = s.memoryMatches(ctx, ids)
	return result, err
}

// matchMemory returns the sections to show, group after group and best match
// first within each, and how many matched in every group.
func (s *Store) matchMemory(ctx context.Context, search api.Search, expression string) ([]int64, api.Matches, error) {
	var total api.Matches
	statement := `SELECT s.id, s.execution_id IS NOT NULL, s.revision, coalesce(d.approved_revision, 0), coalesce(d.revision, 0), ` + supersededSQL +
		memorySourceSQL + `WHERE memory_text MATCH ? AND coalesce(d.project_id, i.project_id) = ?
			AND (s.execution_id IS NULL OR ` + visibleOutcomeSQL + `)`
	args := append([]any{expression, search.ProjectID}, readerArgs(search.Reader)...)
	if search.Type == api.TypeOutcome {
		statement += ` AND s.execution_id IS NOT NULL`
	} else if search.Type != "" {
		statement += ` AND d.type = ?`
		args = append(args, search.Type)
	}
	// A match in a title or a heading says more than one in the body.
	statement += ` ORDER BY bm25(memory_text, 4.0, 6.0, 1.0), s.id`
	rows, err := s.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, total, err
	}
	groups := map[api.Status][]int64{}
	for rows.Next() {
		var id, revision, approved, latest int64
		var outcome, superseded bool
		if err := rows.Scan(&id, &outcome, &revision, &approved, &latest, &superseded); err != nil {
			return nil, total, finishRows(rows, "scan matches", err)
		}
		status := api.StatusOutcome
		if !outcome {
			status = sourceStatus(revision, approved, latest, superseded)
		}
		groups[status] = append(groups[status], id)
	}
	if err := finishRows(rows, "read matches", nil); err != nil {
		return nil, total, err
	}
	total = api.Matches{
		Approved:   len(groups[api.StatusApproved]),
		Outcomes:   len(groups[api.StatusOutcome]),
		Drafts:     len(groups[api.StatusDraft]),
		Superseded: len(groups[api.StatusSuperseded]),
	}
	if search.Type != api.TypeOutcome {
		groups[api.StatusOutcome] = atMost(groups[api.StatusOutcome], api.MaxOutcomes)
	}
	if !search.Drafts {
		delete(groups, api.StatusDraft)
	}
	if !search.Superseded {
		delete(groups, api.StatusSuperseded)
	}
	var ids []int64
	for _, status := range []api.Status{api.StatusApproved, api.StatusOutcome, api.StatusDraft, api.StatusSuperseded} {
		ids = append(ids, atMost(groups[status], search.Limit-len(ids))...)
	}
	return ids, total, nil
}

func atMost(ids []int64, count int) []int64 {
	return ids[:min(len(ids), max(0, count))]
}

// memoryMatches loads the sections found, in the order of ids.
func (s *Store) memoryMatches(ctx context.Context, ids []int64) ([]api.Match, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.revision, coalesce(s.execution_id, 0), s.number, s.bytes,
			coalesce(e.phase, ''), coalesce(d.key, i.key), coalesce(d.type, ''), coalesce(d.approved_revision, 0), coalesce(d.revision, 0), `+supersededSQL+`,
			memory_text.title, memory_text.heading, memory_text.body`+
		memorySourceSQL+`WHERE memory_text.rowid IN (?`+strings.Repeat(`,?`, len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]api.Match, len(ids))
	for rows.Next() {
		var id, approved, latest int64
		var superseded bool
		var phase models.ExecutionPhase
		var match api.Match
		err := rows.Scan(&id, &match.Revision, &match.ExecutionID, &match.Number, &match.Bytes,
			&phase, &match.Key, &match.Type, &approved, &latest, &superseded, &match.Title, &match.Heading, &match.Body)
		if err != nil {
			return nil, finishRows(rows, "scan sections", err)
		}
		match.Status = sourceStatus(match.Revision, approved, latest, superseded)
		if match.ExecutionID > 0 {
			match.Status, match.Type = outcomeStatus(phase), api.TypeOutcome
		}
		byID[id] = match
	}
	if err := finishRows(rows, "read sections", nil); err != nil {
		return nil, err
	}
	matches := make([]api.Match, 0, len(ids))
	for _, id := range ids {
		if match, found := byID[id]; found {
			matches = append(matches, match)
		}
	}
	return matches, nil
}

// MemorySource reads the text a reference names in its project. A document
// that has no approved revision, when the reference asks for it, comes back
// without text and with Revision zero.
func (s *Store) MemorySource(ctx context.Context, ref api.SourceRef) (api.Source, error) {
	var document models.Document
	err := missing(s.orm.WithContext(ctx).Where("project_id = ? AND key = ? COLLATE NOCASE", ref.ProjectID, ref.Key).Take(&document).Error)
	if errors.Is(err, store.ErrMissing) {
		return s.outcomeSource(ctx, ref)
	}
	if err != nil {
		return api.Source{}, err
	}
	if ref.ExecutionID > 0 {
		return api.Source{}, store.ErrMissing
	}
	source := api.Source{
		Key:      document.Key,
		Type:     document.Type,
		Title:    document.Title,
		Revision: ref.Revision,
		Approved: document.ApprovedRevision,
		Latest:   document.Revision,
	}
	if source.Revision == 0 {
		source.Revision = document.ApprovedRevision
		if ref.Latest {
			source.Revision = document.Revision
		}
	}
	err = s.db.QueryRowContext(ctx, `SELECT key FROM documents WHERE supersedes_id = ? AND approved_revision > 0 ORDER BY id DESC LIMIT 1`, document.ID).Scan(&source.SupersededBy)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return api.Source{}, err
	}
	if source.Revision == 0 {
		return source, nil
	}
	source.Status = sourceStatus(source.Revision, document.ApprovedRevision, document.Revision, source.SupersededBy != "")
	var revision models.DocumentRevision
	if err := models.NewDocumentRevisionQuerySet(ctx, s.orm).DocumentIDEq(document.ID).NumberEq(source.Revision).One(&revision); err != nil {
		return api.Source{}, missing(err)
	}
	source.Title, source.Content, source.Sections = revision.Title, revision.Content, markdown.Sections(revision.Content)
	return source, nil
}

func (s *Store) outcomeSource(ctx context.Context, ref api.SourceRef) (api.Source, error) {
	if ref.Revision > 0 {
		return api.Source{}, store.ErrMissing
	}
	var issue models.Issue
	if err := s.orm.WithContext(ctx).Where("project_id = ? AND key = ? COLLATE NOCASE", ref.ProjectID, ref.Key).Take(&issue).Error; err != nil {
		return api.Source{}, missing(err)
	}
	// The index holds a reviewed outcome only with its approving review, so
	// what is not indexed is not read either; an older accepted one stays.
	statement := `SELECT e.id FROM executions e JOIN issues i ON i.id = e.issue_id WHERE e.issue_id = ? AND ` + visibleOutcomeSQL + `
		AND (e.phase = 'ACCEPTED' OR EXISTS (SELECT 1 FROM memory_sections s WHERE s.execution_id = e.id))`
	args := append([]any{issue.ID}, readerArgs(ref.Reader)...)
	if ref.ExecutionID > 0 {
		statement += ` AND e.id = ?`
		args = append(args, ref.ExecutionID)
	}
	var id int64
	err := s.db.QueryRowContext(ctx, statement+` ORDER BY e.id DESC LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Source{}, store.ErrMissing
	}
	if err != nil {
		return api.Source{}, err
	}
	var execution models.Execution
	if err := models.NewExecutionQuerySet(ctx, s.orm).IDEq(id).One(&execution); err != nil {
		return api.Source{}, missing(err)
	}
	content, sections, err := outcomeText(ctx, s.orm, execution)
	if err != nil {
		return api.Source{}, err
	}
	return api.Source{
		Status:      outcomeStatus(execution.Phase),
		Key:         issue.Key,
		Type:        api.TypeOutcome,
		Title:       execution.Metadata.Request.Title,
		Content:     content,
		Sections:    sections,
		ExecutionID: execution.ID,
	}, nil
}
