package sqlite

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// conversationTitleRunes is the longest title a conversation may have.
const conversationTitleRunes = 80

// refuseUnfinishedObjective returns a store.PrimaryConversationError when
// conversation is the primary one of an objective that is not finished: one
// that is not accepted and has no issues, or an issue that is not done.
func refuseUnfinishedObjective(ctx context.Context, tx *sql.Tx, conversation int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT o.key FROM objectives o WHERE o.conversation_id = ?
			AND coalesce((SELECT e.kind FROM objective_events e WHERE e.objective_id = o.id AND e.kind IN ('APPROVED', 'ACCEPTED') ORDER BY e.id DESC LIMIT 1), '') <> 'ACCEPTED'
			AND (NOT EXISTS (SELECT 1 FROM issues i WHERE i.objective_id = o.id)
				OR EXISTS (SELECT 1 FROM issues i WHERE i.objective_id = o.id AND i.status <> 'DONE'))
		ORDER BY o.id`, conversation)
	if err != nil {
		return err
	}
	var objectives []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return finishRows(rows, "scan objectives", err)
		}
		objectives = append(objectives, key)
	}
	if err := finishRows(rows, "read objectives", rows.Err()); err != nil {
		return err
	}
	if len(objectives) > 0 {
		return store.PrimaryConversationError{Objectives: objectives}
	}
	return nil
}

// startConversation starts the primary conversation of an objective, named
// after it.
func startConversation(ctx context.Context, db *gorm.DB, objective models.Objective, agent string, now time.Time) (int64, error) {
	title := strings.Join(strings.Fields(objective.Key+" · "+objective.Title), " ")
	if utf8.RuneCountInString(title) > conversationTitleRunes {
		title = strings.TrimSpace(string([]rune(title)[:conversationTitleRunes-1])) + "…"
	}
	project := objective.ProjectID
	conversation := models.Conversation{
		Type:      models.ConversationTypeAgent,
		RefID:     agent,
		ProjectID: &project,
		Metadata:  models.ConversationMetadata{Title: title, TitleSource: models.TitleSourceManual},
		CreatedAt: now,
		UpdatedAt: now,
	}
	err := conversation.Create(db.WithContext(ctx))
	return conversation.ID, err
}

// primaryConversation returns the conversation a new objective gets: the one
// it was created in, or a new one with the same Lead when that already
// belongs to another objective.
func primaryConversation(ctx context.Context, db *gorm.DB, objective models.Objective, created int64, now time.Time) (int64, error) {
	taken, err := models.NewObjectiveQuerySet(ctx, db).ConversationIDEq(created).Count()
	if err != nil || taken == 0 {
		return created, err
	}
	var first models.Conversation
	if err := models.NewConversationQuerySet(ctx, db).IDEq(created).One(&first); err != nil {
		return 0, missing(err)
	}
	own, err := startConversation(ctx, db, objective, first.RefID, now)
	if err != nil {
		return 0, err
	}
	return own, conversationNote(ctx, db, own, "This is the conversation of "+objective.Key+" ("+objective.Title+
		"). It was created in another objective's conversation, so it has its own: its notes and follow-ups arrive here.", now)
}

// conversationNote writes a system note about an objective's conversation. It
// also keeps a new one from being taken for an empty conversation.
func conversationNote(ctx context.Context, db *gorm.DB, conversation int64, content string, now time.Time) error {
	note := models.Message{
		ConversationID: conversation,
		Type:           models.MessageTypeText,
		SenderType:     models.SenderTypeSystem,
		Sender:         models.UsernameSystem,
		Content:        content,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	return note.Create(db.WithContext(ctx))
}

// activeLead reports whether agent is an active agent with the Lead role.
func activeLead(ctx context.Context, db *gorm.DB, agent int64) (bool, error) {
	var found models.Agent
	if err := models.NewAgentQuerySet(ctx, db).IDEq(agent).One(&found); err != nil {
		return false, missing(err)
	}
	var role models.Role
	if err := models.NewRoleQuerySet(ctx, db).IDEq(found.RoleID).One(&role); err != nil {
		return false, missing(err)
	}
	return found.Status == models.AgentStatusActive && strings.EqualFold(role.Name, models.LeadRole), nil
}

// SetPrimaryConversation gives an objective the conversation set names and
// notes the change in the old and the new one, in one transaction. A stale
// version is store.ErrStale; a target that cannot be the primary one,
// store.ConversationRefusedError.
func (s *Store) SetPrimaryConversation(ctx context.Context, set api.SetConversation) error {
	return s.changeObjective(ctx, set.ObjectiveID, set.Version, set.By, models.ObjectiveEventKindUpdated,
		func(_ *sql.Tx, db *gorm.DB, objective *models.Objective, now time.Time) (*models.ObjectiveEventMetadata, error) {
			current := pointed(objective.ConversationID)
			if current != 0 && set.ConversationID == current {
				return nil, nil
			}
			target, err := conversationTarget(ctx, db, *objective, set, current, now)
			if err != nil {
				return nil, err
			}
			if current != 0 {
				left := objective.Key + " (" + objective.Title + ") has another conversation now: its notes and follow-ups arrive there. This conversation keeps its history."
				if err := conversationNote(ctx, db, current, left, now); err != nil {
					return nil, err
				}
			}
			arrived := "This is now the conversation of " + objective.Key + " (" + objective.Title + "): its notes and follow-ups arrive here. No earlier history was copied; read `antra objective status " + objective.Key + "`."
			if err := conversationNote(ctx, db, target, arrived, now); err != nil {
				return nil, err
			}
			objective.ConversationID = &target
			return &models.ObjectiveEventMetadata{PrimaryConversationID: target}, nil
		})
}

// conversationTarget checks the existing conversation the Owner chose, or
// starts the new one, and returns its id.
func conversationTarget(ctx context.Context, db *gorm.DB, objective models.Objective, set api.SetConversation, current int64, now time.Time) (int64, error) {
	if set.ConversationID == 0 {
		return newTarget(ctx, db, objective, set.AgentID, current, now)
	}
	var target models.Conversation
	if err := models.NewConversationQuerySet(ctx, db).IDEq(set.ConversationID).One(&target); err != nil {
		return 0, missing(err)
	}
	if target.Type != models.ConversationTypeAgent {
		return 0, store.ConversationRefusedError{Reason: "it is not a direct conversation with an agent"}
	}
	if target.ProjectID == nil || *target.ProjectID != objective.ProjectID {
		return 0, store.ConversationRefusedError{Reason: "the conversation is not in the objective's project"}
	}
	if target.Metadata.ArchivedAt != nil {
		return 0, store.ConversationRefusedError{Reason: "the conversation is archived"}
	}
	agent, err := strconv.ParseInt(target.RefID, 10, 64)
	if err != nil {
		return 0, store.ErrMissing
	}
	lead, err := activeLead(ctx, db, agent)
	if err != nil {
		return 0, err
	}
	if !lead {
		return 0, store.ConversationRefusedError{Reason: "its agent is not an active Lead"}
	}
	// The objective's own conversation returned earlier, so every objective
	// found here is another one.
	var others []models.Objective
	if err := models.NewObjectiveQuerySet(ctx, db).ConversationIDEq(target.ID).All(&others); err != nil {
		return 0, err
	}
	if len(others) > 0 {
		return 0, store.ConversationRefusedError{Reason: "it is already the conversation of " + others[0].Key}
	}
	return target.ID, nil
}

// newTarget starts a conversation with agent, or with the Lead of the current
// one when agent is zero.
func newTarget(ctx context.Context, db *gorm.DB, objective models.Objective, agent, current int64, now time.Time) (int64, error) {
	if agent == 0 && current != 0 {
		var old models.Conversation
		if err := models.NewConversationQuerySet(ctx, db).IDEq(current).One(&old); err != nil {
			return 0, missing(err)
		}
		id, err := strconv.ParseInt(old.RefID, 10, 64)
		if err != nil {
			return 0, store.ErrMissing
		}
		agent = id
	}
	if agent <= 0 {
		return 0, store.ConversationRefusedError{Reason: "choose the Lead the new conversation is with"}
	}
	lead, err := activeLead(ctx, db, agent)
	if err != nil {
		return 0, err
	}
	if !lead {
		return 0, store.ConversationRefusedError{Reason: "the agent is not an active Lead"}
	}
	return startConversation(ctx, db, objective, strconv.FormatInt(agent, 10), now)
}

// ConversationOptions lists the active Leads and the direct conversations of
// the objective's project that can become its primary one: not archived, with
// an active Lead and no other objective.
func (s *Store) ConversationOptions(ctx context.Context, objectiveID int64) (api.ConversationOptions, error) {
	options := api.ConversationOptions{Leads: []api.Lead{}, Conversations: []documentapi.Conversation{}}
	var objective models.Objective
	if err := models.NewObjectiveQuerySet(ctx, s.orm).IDEq(objectiveID).One(&objective); err != nil {
		return options, missing(err)
	}
	err := s.orm.WithContext(ctx).Raw(`SELECT a.id, coalesce(nullif(a.name, ''), a.username) AS name, a.harness
		FROM agents a JOIN roles r ON r.id = a.role_id
		WHERE a.status = ? AND lower(r.name) = lower(?) ORDER BY a.id`, models.AgentStatusActive, models.LeadRole).Scan(&options.Leads).Error
	if err != nil || len(options.Leads) == 0 {
		return options, err
	}
	refs := make([]string, len(options.Leads))
	for i, lead := range options.Leads {
		refs[i] = strconv.FormatInt(lead.ID, 10)
	}
	var ids []int64
	err = s.orm.WithContext(ctx).Raw(`SELECT c.id FROM conversations c
		WHERE c.type = 'AGENT' AND c.project_id = ? AND c.ref_id IN ?
			AND NOT EXISTS (SELECT 1 FROM objectives o WHERE o.conversation_id = c.id)
		ORDER BY c.updated_at DESC, c.id DESC`, objective.ProjectID, refs).Scan(&ids).Error
	if err != nil {
		return options, err
	}
	links := make([]models.DocumentLink, len(ids))
	for i, id := range ids {
		links[i] = models.DocumentLink{TargetID: id}
	}
	conversations, err := s.linkedConversations(ctx, links)
	if err != nil {
		return options, err
	}
	for _, id := range ids {
		if conversation := conversations[id]; !conversation.Archived {
			options.Conversations = append(options.Conversations, conversation)
		}
	}
	return options, nil
}
