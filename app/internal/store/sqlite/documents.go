package sqlite

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/markdown"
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
			snippets[id] = markdown.Snippet(content, words[0])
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

func (s *Store) documentSummaries(ctx context.Context, query models.DocumentQuerySet) ([]api.Summary, error) {
	var documents []models.Document
	if err := query.All(&documents); err != nil {
		return nil, err
	}
	keys, err := s.projectKeys(ctx)
	if err != nil {
		return nil, err
	}
	var namedIDs []int64
	for _, document := range documents {
		for _, named := range []*int64{document.PlanID, document.SupersedesID} {
			if named != nil {
				namedIDs = append(namedIDs, *named)
			}
		}
	}
	namedKeys, err := s.documentKeys(ctx, namedIDs)
	if err != nil {
		return nil, err
	}
	var objectives []models.Objective
	if err := s.orm.WithContext(ctx).Select("id", "key").Find(&objectives).Error; err != nil {
		return nil, err
	}
	objectiveKeys := make(map[int64]string, len(objectives))
	for _, objective := range objectives {
		objectiveKeys[objective.ID] = objective.Key
	}
	var replacing []models.Document
	if err := s.orm.WithContext(ctx).Select("id", "key", "supersedes_id").Where("supersedes_id IS NOT NULL AND approved_revision > 0").Order("id").Find(&replacing).Error; err != nil {
		return nil, err
	}
	supersededBy := make(map[int64]string, len(replacing))
	for _, document := range replacing {
		supersededBy[*document.SupersedesID] = document.Key
	}
	result := make([]api.Summary, len(documents))
	for i, document := range documents {
		result[i] = api.Summary{
			Document:     document,
			ProjectKey:   keys[document.ProjectID],
			PlanKey:      namedKeys[pointed(document.PlanID)],
			ObjectiveKey: objectiveKeys[pointed(document.ObjectiveID)],
			Supersedes:   namedKeys[pointed(document.SupersedesID)],
			SupersededBy: supersededBy[document.ID],
		}
	}
	return result, nil
}

func (s *Store) documentKeys(ctx context.Context, ids []int64) (map[int64]string, error) {
	keys := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return keys, nil
	}
	var documents []models.Document
	if err := models.NewDocumentQuerySet(ctx, s.orm).IDIn(ids...).All(&documents); err != nil {
		return nil, err
	}
	for _, document := range documents {
		keys[document.ID] = document.Key
	}
	return keys, nil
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
	result := api.Document{
		Summary:       summaries[0],
		Revisions:     []api.Revision{},
		Issues:        []api.Issue{},
		Conversations: []api.Conversation{},
		Sync:          api.SyncLocal,
	}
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
		UID:           revision.UID,
		Number:        revision.Number,
		Base:          revision.Base,
		Title:         revision.Title,
		ContentSHA256: revision.ContentSHA256,
		Author:        revision.Author,
		Actor:         revision.Actor,
		Note:          revision.Note,
		ApprovedAt:    revision.ApprovedAt,
		ApprovedBy:    revision.ApprovedBy,
		CreatedAt:     revision.CreatedAt,
		Subject:       revision.Subject,
		Impact:        revision.Impact,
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

// documentIssues reads the issues created from a plan, with their status and
// dependency keys.
func (s *Store) documentIssues(ctx context.Context, id int64) ([]api.Issue, error) {
	var links []models.DocumentLink
	if err := models.NewDocumentLinkQuerySet(ctx, s.orm).DocumentIDEq(id).KindEq(models.DocumentLinkIssue).OrderAscByID().All(&links); err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, link := range links {
		ids = append(ids, link.TargetID)
	}
	result := []api.Issue{}
	if len(links) == 0 {
		return result, nil
	}
	var issues []models.Issue
	if err := models.NewIssueQuerySet(ctx, s.orm).IDIn(ids...).All(&issues); err != nil {
		return nil, err
	}
	states, err := s.issueStates(ctx, issues)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]objectiveapi.Issue, len(states))
	for _, state := range states {
		byID[state.ID] = state
	}
	for _, link := range links {
		if issue, ok := byID[link.TargetID]; ok {
			result = append(result, api.Issue{
				ID:        issue.ID,
				Key:       issue.Key,
				Title:     issue.Title,
				Status:    issue.Status,
				Revision:  link.Revision,
				DependsOn: issue.DependsOn,
			})
		}
	}
	return result, nil
}

// CreateDocument stores a document and its first revision. The key takes the
// next number of the project and type.
func (s *Store) CreateDocument(ctx context.Context, create api.Create, uid, revisionUID, objectiveUID string) (int64, error) {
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
			UID:       uid,
			Key:       fmt.Sprintf("%s%d", keyPrefix, number),
			ProjectID: create.ProjectID,
			Type:      create.Type,
			Title:     create.Title,
			Revision:  1,
			Author:    create.Author.Name,
			Version:   1,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if create.ConversationID > 0 {
			conversation := create.ConversationID
			document.ConversationID = &conversation
		}
		if create.ObjectiveID > 0 {
			document.ObjectiveID = &create.ObjectiveID
		}
		if create.SupersedesID > 0 {
			document.SupersedesID = &create.SupersedesID
		}
		subject := models.ReportSubject{}
		if create.Report != nil {
			plan := create.Report.PlanID
			document.PlanID = &plan
			subject = reportSubject(*create.Report)
			// A report belongs to the objective of the plan it verifies.
			var verified models.Document
			if err := models.NewDocumentQuerySet(ctx, db).IDEq(plan).One(&verified); err != nil {
				return missing(err)
			}
			document.ObjectiveID = verified.ObjectiveID
		}
		if err := joinObjective(ctx, tx, create, &document, objectiveUID); err != nil {
			return err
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
		if document.ObjectiveID != nil {
			by := objectiveapi.By{Name: create.Author.Name, Actor: create.Author.Actor, ConversationID: create.ConversationID}
			member := models.ObjectiveMember{DocumentID: document.ID, Key: document.Key}
			if err := moveMember(ctx, db, document.ProjectID, 0, *document.ObjectiveID, by, member, now); err != nil {
				return err
			}
		}
		if err := indexDocument(ctx, db, created); err != nil {
			return err
		}
		return linkConversation(ctx, db, created, 1, create.ConversationID, now)
	})
	return created, err
}

// joinObjective gives a plan its objective: the one named, which must not
// have a plan yet, or a new one with the plan's title.
func joinObjective(ctx context.Context, tx *sql.Tx, create api.Create, document *models.Document, uid string) error {
	if document.Type != models.DocumentTypePlan {
		return nil
	}
	if document.ObjectiveID == nil {
		objective, err := newObjective(ctx, tx, objectiveapi.Create{ProjectID: create.ProjectID, Title: create.Title,
			By: objectiveapi.By{Name: create.Author.Name, Actor: create.Author.Actor, ConversationID: create.ConversationID}}, uid)
		if err != nil {
			return err
		}
		document.ObjectiveID = &objective.ID
		return nil
	}
	count, err := models.NewDocumentQuerySet(ctx, bind(tx)).ObjectiveIDEq(*document.ObjectiveID).TypeEq(models.DocumentTypePlan).Count()
	if err != nil {
		return err
	}
	if count > 0 {
		return store.ErrPlanExists
	}
	return nil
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
		UID:           uid,
		DocumentID:    document,
		Number:        number,
		Base:          base,
		Title:         title,
		Content:       content,
		ContentSHA256: hex.EncodeToString(digest[:]),
		Author:        author.Name,
		Actor:         author.Actor,
		Note:          note,
		Impact:        models.ImpactMaterial,
		CreatedAt:     now,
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
	link := models.DocumentLink{
		DocumentID: document,
		Revision:   revision,
		Kind:       models.DocumentLinkConversation,
		TargetID:   conversation,
		CreatedAt:  now,
	}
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
		revision.Subject, revision.Impact = subject, cmp.Or(update.Impact, models.ImpactMaterial)
		if err := revision.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(document.ID).RevisionEq(document.Revision).GetUpdater().
			SetRevision(number).SetTitle(update.Title).SetVersion(document.Version + 1).SetUpdatedAt(now)
		if err := singleUpdate(updated.UpdateNum()); err != nil {
			return err
		}
		if err := indexDocument(ctx, db, document.ID); err != nil {
			return err
		}
		return linkConversation(ctx, db, document.ID, number, update.ConversationID, now)
	})
	return number, err
}

// ApproveDocumentRevision records the Owner's approval of the latest revision
// of a document that no objective approves: a standalone one, a report or a
// retrospective. Approving a revision again changes nothing; approving one
// that is no longer the latest is stale.
func (s *Store) ApproveDocumentRevision(ctx context.Context, id, number int64, by string) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var document models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(id).One(&document); err != nil {
			return missing(err)
		}
		if document.ObjectiveID != nil && objectiveapi.Approvable(document.Type) {
			return store.ErrObjectiveOwned
		}
		if document.ApprovedRevision >= number && number > 0 {
			return nil
		}
		if number < 1 || number > document.Revision {
			return store.ErrMissing
		}
		if number != document.Revision {
			return store.ErrStale
		}
		_, err := approveRevision(ctx, db, document, by, time.Now().UTC())
		return err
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

// ConversationDocuments lists the revisions shown in a conversation, oldest
// first, each with its document and the Markdown of that revision.
func (s *Store) ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error) {
	var links []models.DocumentLink
	if err := models.NewDocumentLinkQuerySet(ctx, s.orm).KindEq(models.DocumentLinkConversation).TargetIDEq(conversationID).OrderAscByID().All(&links); err != nil {
		return nil, err
	}
	// An objective's primary conversation shows its plan, even when no link
	// was written there.
	var homed []models.Document
	err := s.orm.WithContext(ctx).Where("type = 'PLAN' AND objective_id IN (SELECT id FROM objectives WHERE conversation_id = ?)", conversationID).Order("id").Find(&homed).Error
	if err != nil {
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
