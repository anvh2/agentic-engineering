package sqlite

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// documentPrefixes is the type part of a document key, as in AEP-PLAN-1.
var documentPrefixes = map[models.DocumentType]string{
	models.DocumentTypePlan:          "PLAN",
	models.DocumentTypeDesign:        "DESIGN",
	models.DocumentTypeDecision:      "DECISION",
	models.DocumentTypeSpecification: "SPEC",
	models.DocumentTypeGuideline:     "GUIDE",
	models.DocumentTypeRetrospective: "RETRO",
	models.DocumentTypeGeneral:       "DOC",
	models.DocumentTypeReport:        "REPORT",
}

const snippetRunes = 160

// Documents lists one project's documents, newest change first. A text query
// matches the title or the latest revision's Markdown and must contain every
// word, case ignored.
func (s *Store) Documents(ctx context.Context, query api.Query) ([]api.Summary, error) {
	statement := `SELECT d.id, r.content FROM documents d
		JOIN document_revisions r ON r.document_id = d.id AND r.number = d.revision
		WHERE d.project_id = ?`
	args := []any{query.ProjectID}
	if query.Type != "" {
		statement += ` AND d.type = ?`
		args = append(args, query.Type)
	}
	words := strings.Fields(strings.ToLower(query.Text))
	for _, word := range words {
		statement += ` AND (instr(lower(d.title), ?) > 0 OR instr(lower(r.content), ?) > 0)`
		args = append(args, word, word)
	}
	statement += ` ORDER BY d.updated_at DESC, d.id DESC`
	rows, err := s.db.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	var ids []int64
	snippets := map[int64]string{}
	for rows.Next() {
		var id int64
		var content string
		if err := rows.Scan(&id, &content); err != nil {
			return nil, finishRows(rows, "scan documents", err)
		}
		ids = append(ids, id)
		if len(words) > 0 {
			snippets[id] = snippet(content, words[0])
		}
	}
	if err := finishRows(rows, "read documents", nil); err != nil {
		return nil, err
	}
	result := []api.Summary{}
	if len(ids) == 0 {
		return result, nil
	}
	summaries, err := s.documentSummaries(ctx, models.NewDocumentQuerySet(ctx, s.orm).IDIn(ids...))
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]api.Summary, len(summaries))
	for _, summary := range summaries {
		summary.Snippet = snippets[summary.ID]
		byID[summary.ID] = summary
	}
	for _, id := range ids {
		result = append(result, byID[id])
	}
	return result, nil
}

// snippet returns the text around the first match of word, on one line.
func snippet(content, word string) string {
	runes := []rune(content)
	lower := []rune(strings.ToLower(content))
	at := strings.Index(string(lower), word)
	if at < 0 {
		at = 0
	} else {
		at = len([]rune(string(lower)[:at]))
	}
	start := max(0, at-snippetRunes/3)
	end := min(len(runes), start+snippetRunes)
	text := strings.Join(strings.Fields(string(runes[start:end])), " ")
	if start > 0 {
		text = "…" + text
	}
	if end < len(runes) {
		text += "…"
	}
	return text
}

func (s *Store) documentSummaries(ctx context.Context, query models.DocumentQuerySet) ([]api.Summary, error) {
	var documents []models.Document
	if err := query.All(&documents); err != nil {
		return nil, err
	}
	keys, err := s.projectKeys(ctx)
	if err != nil {
		return nil, err
	}
	var planIDs []int64
	for _, document := range documents {
		if document.PlanID != nil {
			planIDs = append(planIDs, *document.PlanID)
		}
	}
	planKeys := map[int64]string{}
	if len(planIDs) > 0 {
		var plans []models.Document
		if err := models.NewDocumentQuerySet(ctx, s.orm).IDIn(planIDs...).All(&plans); err != nil {
			return nil, err
		}
		for _, plan := range plans {
			planKeys[plan.ID] = plan.Key
		}
	}
	result := make([]api.Summary, len(documents))
	for i, document := range documents {
		result[i] = api.Summary{Document: document, ProjectKey: keys[document.ProjectID]}
		if document.PlanID != nil {
			result[i].PlanKey = planKeys[*document.PlanID]
		}
	}
	return result, nil
}

func (s *Store) projectKeys(ctx context.Context) (map[int64]string, error) {
	var projects []models.Project
	if err := models.NewProjectQuerySet(ctx, s.orm).All(&projects); err != nil {
		return nil, err
	}
	keys := make(map[int64]string, len(projects))
	for _, project := range projects {
		keys[project.ID] = project.Key
	}
	return keys, nil
}

// DocumentID resolves a document reference: its numeric id, its key such as
// AEP-PLAN-1 (case ignored) or its UID.
func (s *Store) DocumentID(ctx context.Context, ref string) (int64, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, store.ErrMissing
	}
	var document models.Document
	query := models.NewDocumentQuerySet(ctx, s.orm)
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		query = query.IDEq(id)
	} else if strings.Count(ref, "-") == 4 && len(ref) == 36 {
		query = query.UIDEq(strings.ToLower(ref))
	} else {
		query = query.KeyEq(strings.ToUpper(ref))
	}
	if err := query.One(&document); err != nil {
		return 0, missing(err)
	}
	return document.ID, nil
}

// Document reads a document with the content of revision number, or of the
// latest revision when number is zero, its history and its links.
func (s *Store) Document(ctx context.Context, id, number int64) (api.Document, error) {
	summaries, err := s.documentSummaries(ctx, models.NewDocumentQuerySet(ctx, s.orm).IDEq(id))
	if err != nil {
		return api.Document{}, err
	}
	if len(summaries) == 0 {
		return api.Document{}, store.ErrMissing
	}
	result := api.Document{Summary: summaries[0], Revisions: []api.Revision{}, Issues: []api.Issue{}, Conversations: []api.Conversation{}, Sync: api.SyncLocal}
	if number == 0 {
		number = result.Revision
	}
	var revisions []models.DocumentRevision
	if err := models.NewDocumentRevisionQuerySet(ctx, s.orm).DocumentIDEq(id).OrderDescByNumber().All(&revisions); err != nil {
		return api.Document{}, err
	}
	found := false
	for _, revision := range revisions {
		view := revisionView(revision)
		if revision.Number == number {
			result.Shown, found = view, true
			result.Shown.Content = revision.Content
		}
		result.Revisions = append(result.Revisions, view)
	}
	if !found {
		return api.Document{}, store.ErrMissing
	}
	if result.Issues, err = s.documentIssues(ctx, id); err != nil {
		return api.Document{}, err
	}
	var links []models.DocumentLink
	if err := models.NewDocumentLinkQuerySet(ctx, s.orm).DocumentIDEq(id).KindEq(models.DocumentLinkConversation).OrderAscByID().All(&links); err != nil {
		return api.Document{}, err
	}
	conversations, err := s.linkedConversations(ctx, links)
	if err != nil {
		return api.Document{}, err
	}
	for _, link := range links {
		if conversation, ok := conversations[link.TargetID]; ok {
			conversation.Revision, conversation.CreatedAt = link.Revision, link.CreatedAt
			result.Conversations = append(result.Conversations, conversation)
		}
	}
	return result, nil
}

func revisionView(revision models.DocumentRevision) api.Revision {
	return api.Revision{
		UID: revision.UID, Number: revision.Number, Base: revision.Base, Title: revision.Title, ContentSHA256: revision.ContentSHA256,
		Author: revision.Author, Actor: revision.Actor, Note: revision.Note, ApprovedAt: revision.ApprovedAt, ApprovedBy: revision.ApprovedBy, CreatedAt: revision.CreatedAt, Subject: revision.Subject,
	}
}

func (s *Store) linkedConversations(ctx context.Context, links []models.DocumentLink) (map[int64]api.Conversation, error) {
	ids := make([]int64, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.TargetID)
	}
	result := map[int64]api.Conversation{}
	if len(ids) == 0 {
		return result, nil
	}
	var conversations []models.Conversation
	if err := models.NewConversationQuerySet(ctx, s.orm).IDIn(ids...).All(&conversations); err != nil {
		return nil, err
	}
	var agentIDs []int64
	for _, conversation := range conversations {
		view := api.Conversation{ID: conversation.ID, Title: conversation.Metadata.Title, Archived: conversation.Metadata.ArchivedAt != nil}
		if conversation.ProjectID != nil {
			view.ProjectID = *conversation.ProjectID
		}
		if conversation.Type == models.ConversationTypeAgent {
			view.AgentID, _ = strconv.ParseInt(conversation.RefID, 10, 64)
			agentIDs = append(agentIDs, view.AgentID)
		}
		result[conversation.ID] = view
	}
	if err := s.nameConversations(ctx, result, agentIDs); err != nil {
		return nil, err
	}
	return result, nil
}

// nameConversations adds the agent and, for an untitled conversation, its
// first message as the title, the way the chat list names it.
func (s *Store) nameConversations(ctx context.Context, conversations map[int64]api.Conversation, agentIDs []int64) error {
	if len(agentIDs) > 0 {
		var agents []models.Agent
		if err := models.NewAgentQuerySet(ctx, s.orm).IDIn(agentIDs...).All(&agents); err != nil {
			return err
		}
		for id, view := range conversations {
			for _, agent := range agents {
				if agent.ID == view.AgentID {
					view.AgentName, view.AgentHarness = cmp.Or(agent.Name, agent.Username), string(agent.Harness)
				}
			}
			conversations[id] = view
		}
	}
	for id, view := range conversations {
		if view.Title != "" {
			continue
		}
		var first string
		err := s.orm.WithContext(ctx).Raw(`SELECT coalesce((SELECT content FROM messages WHERE conversation_id = ? AND sender_type = 'HUMAN' ORDER BY id LIMIT 1), '')`, id).Scan(&first).Error
		if err != nil {
			return err
		}
		view.Title = conversationTitle(first)
		conversations[id] = view
	}
	return nil
}

// conversationTitle shortens a first message to a title.
func conversationTitle(prompt string) string {
	title := strings.Join(strings.Fields(prompt), " ")
	if utf8.RuneCountInString(title) <= 60 {
		return title
	}
	cut := string([]rune(title)[:60])
	if space := strings.LastIndex(cut, " "); space > 30 {
		cut = cut[:space]
	}
	return strings.TrimSpace(cut) + "…"
}

// IssuePlans lists the plan of every issue of a project that has one.
func (s *Store) IssuePlans(ctx context.Context, projectID int64) ([]api.IssuePlan, error) {
	result := []api.IssuePlan{}
	err := s.orm.WithContext(ctx).Raw(`SELECT l.target_id AS issue_id, d.id AS document_id, d.project_id, d.key, d.title, l.revision, d.approved_revision
		FROM document_links l JOIN documents d ON d.id = l.document_id
		WHERE l.kind = 'ISSUE' AND d.project_id = ? ORDER BY l.target_id`, projectID).Scan(&result).Error
	return result, err
}

// documentIssues reads a plan's issues with their status and dependency keys.
func (s *Store) documentIssues(ctx context.Context, id int64) ([]api.Issue, error) {
	var links []models.DocumentLink
	if err := models.NewDocumentLinkQuerySet(ctx, s.orm).DocumentIDEq(id).KindEq(models.DocumentLinkIssue).OrderAscByID().All(&links); err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, link := range links {
		ids = append(ids, link.TargetID)
		ids = append(ids, link.DependsOn...)
	}
	result := []api.Issue{}
	if len(links) == 0 {
		return result, nil
	}
	var issues []models.Issue
	if err := models.NewIssueQuerySet(ctx, s.orm).IDIn(ids...).All(&issues); err != nil {
		return nil, err
	}
	byID := make(map[int64]models.Issue, len(issues))
	for _, issue := range issues {
		byID[issue.ID] = issue
	}
	for _, link := range links {
		issue, ok := byID[link.TargetID]
		if !ok {
			continue
		}
		view := api.Issue{ID: issue.ID, Key: issue.Key, Title: issue.Title, Status: issue.Status, Revision: link.Revision, DependsOn: []string{}}
		for _, dependency := range link.DependsOn {
			if blocking, ok := byID[dependency]; ok {
				view.DependsOn = append(view.DependsOn, blocking.Key)
			}
		}
		result = append(result, view)
	}
	return result, nil
}

// CreateDocument stores a document and its first revision. The key takes the
// next number of the project and type.
func (s *Store) CreateDocument(ctx context.Context, create api.Create, uid, revisionUID string) (int64, error) {
	prefix, ok := documentPrefixes[create.Type]
	if !ok {
		return 0, fmt.Errorf("unknown document type %q", create.Type)
	}
	var created int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var project models.Project
		if err := models.NewProjectQuerySet(ctx, db).IDEq(create.ProjectID).One(&project); err != nil {
			return missing(err)
		}
		keyPrefix := project.Key + "-" + prefix + "-"
		var number int64
		err := tx.QueryRowContext(ctx, `SELECT coalesce(max(cast(substr(key, length(?) + 1) AS INTEGER)), 0) + 1
			FROM documents WHERE substr(key, 1, length(?)) = ?`, keyPrefix, keyPrefix, keyPrefix).Scan(&number)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		document := models.Document{
			UID: uid, Key: fmt.Sprintf("%s%d", keyPrefix, number), ProjectID: create.ProjectID, Type: create.Type, Title: create.Title,
			Revision: 1, Orchestration: models.OrchestrationIdle, FollowUps: models.FollowUpsOff, Author: create.Author.Name, Version: 1, CreatedAt: now, UpdatedAt: now,
		}
		if create.ConversationID > 0 {
			conversation := create.ConversationID
			document.ConversationID = &conversation
		}
		// A home belongs to one plan: a plan written in another plan's home
		// gets a new conversation of the same Lead.
		var home *models.Conversation
		if create.Type == models.DocumentTypePlan && create.ConversationID > 0 {
			ownHome, err := newHomeIfTaken(ctx, db, document, create.ConversationID, now)
			if err != nil {
				return err
			}
			home = ownHome
		}
		if home != nil {
			document.ConversationID = &home.ID
		}
		subject := models.ReportSubject{}
		if create.Report != nil {
			plan := create.Report.PlanID
			document.PlanID = &plan
			subject = reportSubject(*create.Report)
		}
		if err := document.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		created = document.ID
		revision := newRevision(revisionUID, created, 1, 0, create.Title, create.Content, create.Note, create.Author, now)
		revision.Subject = subject
		if err := revision.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		if err := linkConversation(ctx, db, created, 1, create.ConversationID, now); err != nil {
			return err
		}
		if home == nil {
			return nil
		}
		if err := linkConversation(ctx, db, created, 1, home.ID, now); err != nil {
			return err
		}
		return homeNote(ctx, db, home.ID, "This is the conversation of "+document.Key+" ("+document.Title+"). It was written in another plan's conversation, so it has its own: its plan notes and follow-ups arrive here.", now)
	})
	return created, err
}

// reportSubject is what a REPORT revision stores: the verdict and each commit
// with the repository the service resolved.
func reportSubject(report api.Report) models.ReportSubject {
	subject := models.ReportSubject{Verdict: report.Verdict, Commits: make([]models.ReportCommit, len(report.Commits))}
	for i, commit := range report.Commits {
		subject.Commits[i] = models.ReportCommit{RepositoryID: commit.RepositoryID, Repository: commit.Repository, SHA: commit.SHA}
	}
	return subject
}

func newRevision(uid string, document, number, base int64, title, content, note string, author api.Author, now time.Time) models.DocumentRevision {
	digest := sha256.Sum256([]byte(content))
	return models.DocumentRevision{
		UID: uid, DocumentID: document, Number: number, Base: base, Title: title, Content: content, ContentSHA256: hex.EncodeToString(digest[:]),
		Author: author.Name, Actor: author.Actor, Note: note, CreatedAt: now,
	}
}

func linkConversation(ctx context.Context, db *gorm.DB, document, revision, conversation int64, now time.Time) error {
	if conversation <= 0 {
		return nil
	}
	count, err := models.NewDocumentLinkQuerySet(ctx, db).DocumentIDEq(document).KindEq(models.DocumentLinkConversation).TargetIDEq(conversation).RevisionEq(revision).Count()
	if err != nil || count > 0 {
		return err
	}
	link := models.DocumentLink{DocumentID: document, Revision: revision, Kind: models.DocumentLinkConversation, TargetID: conversation, DependsOn: []int64{}, CreatedAt: now}
	return link.Create(db.WithContext(ctx))
}

// ReviseDocument stores a new revision edited from update.Base and returns
// its number. A base that is not the latest revision is stale: someone else
// wrote in between, and the caller must read and merge first. Sending the
// latest title and content again stores nothing and returns the latest
// number, so a repeated request does not add a revision.
func (s *Store) ReviseDocument(ctx context.Context, update api.Update, revisionUID string) (int64, error) {
	var number int64
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(update.DocumentID).One(&document); err != nil {
			return missing(err)
		}
		var latest models.DocumentRevision
		if err := models.NewDocumentRevisionQuerySet(ctx, db).DocumentIDEq(document.ID).NumberEq(document.Revision).One(&latest); err != nil {
			return missing(err)
		}
		now := time.Now().UTC()
		subject := latest.Subject
		if update.Report != nil {
			subject = reportSubject(*update.Report)
		}
		if latest.Title == update.Title && latest.Content == update.Content && reflect.DeepEqual(latest.Subject, subject) {
			number = latest.Number
			return linkConversation(ctx, db, document.ID, number, update.ConversationID, now)
		}
		if update.Base != document.Revision {
			return store.ErrStale
		}
		number = document.Revision + 1
		revision := newRevision(revisionUID, document.ID, number, update.Base, update.Title, update.Content, update.Note, update.Author, now)
		revision.Subject = subject
		if err := revision.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(document.ID).RevisionEq(document.Revision).GetUpdater().
			SetRevision(number).SetTitle(update.Title).SetVersion(document.Version + 1).SetUpdatedAt(now)
		if err := singleUpdate(updated.UpdateNum()); err != nil {
			return err
		}
		return linkConversation(ctx, db, document.ID, number, update.ConversationID, now)
	})
	return number, err
}

// ApproveDocumentRevision records the Owner's approval of the latest revision
// and lets Antra start the plan's ready issues. Approving a revision again
// changes nothing; approving one that is no longer the latest is stale.
func (s *Store) ApproveDocumentRevision(ctx context.Context, id, number int64, by string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(id).One(&document); err != nil {
			return missing(err)
		}
		var revision models.DocumentRevision
		if err := models.NewDocumentRevisionQuerySet(ctx, db).DocumentIDEq(id).NumberEq(number).One(&revision); err != nil {
			return missing(err)
		}
		if revision.ApprovedAt != nil && document.ApprovedRevision >= number {
			return nil
		}
		if number != document.Revision {
			return store.ErrStale
		}
		now := time.Now().UTC()
		if revision.ApprovedAt == nil {
			approval := models.NewDocumentRevisionQuerySet(ctx, db).IDEq(revision.ID).GetUpdater().SetApprovedAt(&now).SetApprovedBy(by)
			if err := singleUpdate(approval.UpdateNum()); err != nil {
				return err
			}
		}
		// Approval starts the plan or resumes one paused for the change; a
		// plan the Owner stopped stays stopped until the Owner resumes it.
		orchestration := models.OrchestrationRunning
		if document.Orchestration == models.OrchestrationStopped {
			orchestration = models.OrchestrationStopped
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(id).VersionEq(document.Version).GetUpdater().
			SetApprovedRevision(number).SetOrchestration(orchestration).SetVersion(document.Version + 1).SetUpdatedAt(now)
		return singleUpdate(updated.UpdateNum())
	})
}

// SetOrchestration changes whether Antra starts the plan's ready issues.
// Only a plan with an approved revision may run.
func (s *Store) SetOrchestration(ctx context.Context, id int64, state models.Orchestration) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(id).One(&document); err != nil {
			return missing(err)
		}
		if document.Orchestration == state {
			return nil
		}
		if state == models.OrchestrationRunning && document.ApprovedRevision == 0 {
			return store.ErrStale
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(id).VersionEq(document.Version).GetUpdater().
			SetOrchestration(state).SetVersion(document.Version + 1).SetUpdatedAt(time.Now().UTC())
		return singleUpdate(updated.UpdateNum())
	})
}

// SetFollowUps records whether Antra gives the plan's Lead follow-up turns.
func (s *Store) SetFollowUps(ctx context.Context, id int64, state models.FollowUps) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(id).One(&document); err != nil {
			return missing(err)
		}
		if document.FollowUps == state {
			return nil
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(id).VersionEq(document.Version).GetUpdater().
			SetFollowUps(state).SetVersion(document.Version + 1).SetUpdatedAt(time.Now().UTC())
		return singleUpdate(updated.UpdateNum())
	})
}

// agentMessages narrows a message query to direct agent conversations, the
// only ones plan notes and their carriers are written in.
const agentMessages = `conversation_id IN (SELECT id FROM conversations WHERE type = 'AGENT') AND json_valid(metadata)`

// RecordPlanEvent appends a plan-event note to the home conversation of its
// plan, unless a note with the same key is already stored in any conversation.
// It reports whether it wrote one; a plan without a home gets none. The home
// is read, checked and written in one transaction, so a repeated notification,
// a restart or a move never writes a note twice.
func (s *Store) RecordPlanEvent(ctx context.Context, note models.Message) (bool, error) {
	if note.Metadata.PlanEvent == nil || note.Metadata.PlanEvent.Key == "" {
		return false, store.ErrStale
	}
	written := false
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(note.Metadata.PlanEvent.DocumentID).One(&document); err != nil {
			return missing(err)
		}
		if document.ConversationID == nil {
			return nil
		}
		var n int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE `+agentMessages+`
			AND json_extract(metadata, '$.plan_event.key') = ?`, note.Metadata.PlanEvent.Key).Scan(&n)
		if err != nil || n > 0 {
			return err
		}
		now := time.Now().UTC()
		note.ID, note.ConversationID, note.CreatedAt, note.UpdatedAt = 0, *document.ConversationID, now, now
		if err := note.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		written = true
		return nil
	})
	return written, err
}

// PlanNotes lists, oldest first, the latest plan-event notes written for a
// plan, in whichever conversation each is stored.
func (s *Store) PlanNotes(ctx context.Context, documentID int64, limit int) ([]models.Message, error) {
	var messages []models.Message
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM messages WHERE `+agentMessages+`
		AND json_extract(metadata, '$.plan_event.document_id') = ? ORDER BY id DESC LIMIT ?`, documentID, limit).Scan(&messages).Error
	if err != nil {
		return nil, err
	}
	slices.Reverse(messages)
	return messages, nil
}

// PlanCarriers lists, oldest first, the latest prompts that carried notes of
// the plan with UID uid and key key, in whichever conversation each is stored,
// with the error of the agent reply that followed each one there.
func (s *Store) PlanCarriers(ctx context.Context, uid, key string, limit int) ([]api.Carrier, error) {
	var replies []struct {
		ID         int64
		ReplyError string
	}
	err := s.orm.WithContext(ctx).Raw(`SELECT m.id, coalesce((SELECT CASE WHEN json_valid(r.metadata) THEN json_extract(r.metadata, '$.error') END
			FROM messages r WHERE r.conversation_id = m.conversation_id AND r.id > m.id AND r.sender_type = 'AGENT' ORDER BY r.id LIMIT 1), '') AS reply_error
		FROM messages m WHERE `+agentMessages+` AND json_extract(metadata, '$.follow_up') IS NOT NULL
			AND (json_extract(metadata, '$.follow_up.plan') = ?
				OR EXISTS (SELECT 1 FROM json_each(m.metadata, '$.follow_up.carries') c WHERE instr(c.value, ?) = 1))
		ORDER BY m.id DESC LIMIT ?`, key, uid+":", limit).Scan(&replies).Error
	if err != nil || len(replies) == 0 {
		return nil, err
	}
	ids := make([]int64, len(replies))
	failed := make(map[int64]string, len(replies))
	for i, reply := range replies {
		ids[i], failed[reply.ID] = reply.ID, reply.ReplyError
	}
	var messages []models.Message
	if err := models.NewMessageQuerySet(ctx, s.orm).IDIn(ids...).OrderAscByID().All(&messages); err != nil {
		return nil, err
	}
	carriers := make([]api.Carrier, 0, len(messages))
	for _, message := range messages {
		if f := message.Metadata.FollowUp; f != nil {
			carriers = append(carriers, api.Carrier{FollowUp: *f, At: message.CreatedAt, ReplyError: failed[message.ID]})
		}
	}
	return carriers, nil
}

// LinkIssue ties an issue to the plan's approved revision, or updates the
// dependencies of an issue already tied to it. An issue belongs to one plan,
// of its own project, and a plan without an approved revision takes none.
func (s *Store) LinkIssue(ctx context.Context, link api.IssueLink) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(link.DocumentID).One(&document); err != nil {
			return missing(err)
		}
		if document.ApprovedRevision == 0 {
			return store.ErrStale
		}
		ids := append([]int64{link.IssueID}, link.DependsOn...)
		count, err := models.NewIssueQuerySet(ctx, db).IDIn(ids...).ProjectIDEq(document.ProjectID).Count()
		if err != nil {
			return err
		}
		if int(count) != len(unique(ids)) {
			return store.ErrMissing
		}
		var existing models.DocumentLink
		err = models.NewDocumentLinkQuerySet(ctx, db).KindEq(models.DocumentLinkIssue).TargetIDEq(link.IssueID).One(&existing)
		dependsOn := unique(link.DependsOn)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// A newer revision is a change the Owner has not approved yet:
			// issues already created go on, new ones wait for approval.
			if document.Revision > document.ApprovedRevision {
				return store.ErrRevisionPending
			}
			created := models.DocumentLink{DocumentID: document.ID, Revision: document.ApprovedRevision, Kind: models.DocumentLinkIssue,
				TargetID: link.IssueID, DependsOn: dependsOn, CreatedAt: time.Now().UTC()}
			return created.Create(db.WithContext(ctx))
		}
		if err != nil {
			return err
		}
		if existing.DocumentID != document.ID {
			return store.ErrStale
		}
		existing.DependsOn = dependsOn
		return db.WithContext(ctx).Model(&existing).Select("depends_on").Updates(&existing).Error
	})
}

func unique(ids []int64) []int64 {
	seen := map[int64]bool{}
	result := []int64{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result
}

// IssuePlan returns the plan an issue belongs to and its link; found is
// false for an issue outside every plan.
func (s *Store) IssuePlan(ctx context.Context, issueID int64) (models.Document, models.DocumentLink, bool, error) {
	var link models.DocumentLink
	err := models.NewDocumentLinkQuerySet(ctx, s.orm).KindEq(models.DocumentLinkIssue).TargetIDEq(issueID).One(&link)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.Document{}, models.DocumentLink{}, false, nil
	}
	if err != nil {
		return models.Document{}, models.DocumentLink{}, false, err
	}
	var document models.Document
	if err := models.NewDocumentQuerySet(ctx, s.orm).IDEq(link.DocumentID).One(&document); err != nil {
		return models.Document{}, models.DocumentLink{}, false, missing(err)
	}
	return document, link, true, nil
}

// PlanIssueLinks lists the issue links of a plan.
func (s *Store) PlanIssueLinks(ctx context.Context, id int64) ([]models.DocumentLink, error) {
	var links []models.DocumentLink
	err := models.NewDocumentLinkQuerySet(ctx, s.orm).DocumentIDEq(id).KindEq(models.DocumentLinkIssue).OrderAscByID().All(&links)
	return links, err
}

// RunningPlans lists the plans whose orchestration runs.
func (s *Store) RunningPlans(ctx context.Context) ([]models.Document, error) {
	var documents []models.Document
	err := models.NewDocumentQuerySet(ctx, s.orm).OrchestrationEq(models.OrchestrationRunning).OrderAscByID().All(&documents)
	return documents, err
}

// ConversationDocuments lists the revisions shown in a conversation, oldest
// first, each with its document and the Markdown of that revision.
func (s *Store) ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error) {
	var links []models.DocumentLink
	if err := models.NewDocumentLinkQuerySet(ctx, s.orm).KindEq(models.DocumentLinkConversation).TargetIDEq(conversationID).OrderAscByID().All(&links); err != nil {
		return nil, err
	}
	// A plan's home shows it, even when no link was written there.
	var homed []models.Document
	if err := models.NewDocumentQuerySet(ctx, s.orm).ConversationIDEq(conversationID).TypeEq(models.DocumentTypePlan).OrderAscByID().All(&homed); err != nil {
		return nil, err
	}
	for _, plan := range homed {
		if !slices.ContainsFunc(links, func(link models.DocumentLink) bool { return link.DocumentID == plan.ID }) {
			links = append(links, models.DocumentLink{DocumentID: plan.ID, Revision: plan.Revision, CreatedAt: plan.UpdatedAt})
		}
	}
	result := []api.Shown{}
	if len(links) == 0 {
		return result, nil
	}
	ids := make([]int64, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.DocumentID)
	}
	summaries, err := s.documentSummaries(ctx, models.NewDocumentQuerySet(ctx, s.orm).IDIn(ids...))
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]api.Summary, len(summaries))
	for _, summary := range summaries {
		byID[summary.ID] = summary
	}
	var revisions []models.DocumentRevision
	if err := models.NewDocumentRevisionQuerySet(ctx, s.orm).DocumentIDIn(ids...).All(&revisions); err != nil {
		return nil, err
	}
	type at struct{ document, number int64 }
	byNumber := make(map[at]models.DocumentRevision, len(revisions))
	for _, revision := range revisions {
		byNumber[at{revision.DocumentID, revision.Number}] = revision
	}
	for _, link := range links {
		revision, ok := byNumber[at{link.DocumentID, link.Revision}]
		if !ok {
			continue
		}
		view := revisionView(revision)
		view.Content = revision.Content
		result = append(result, api.Shown{Summary: byID[link.DocumentID], Shown: view, At: link.CreatedAt})
	}
	return result, nil
}
