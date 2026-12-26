package sqlite

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// homeTitleRunes is the longest title a conversation may have.
const homeTitleRunes = 80

// refuseUnfinishedHome returns a store.PlanHomeError when conversation is the
// home of a plan that is not finished: one without issues, or with an issue
// that is not done.
func refuseUnfinishedHome(ctx context.Context, tx *sql.Tx, conversation int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT d.key FROM documents d WHERE d.type = 'PLAN' AND d.conversation_id = ? AND (
			NOT EXISTS (SELECT 1 FROM document_links l WHERE l.document_id = d.id AND l.kind = 'ISSUE')
			OR EXISTS (SELECT 1 FROM document_links l JOIN issues i ON i.id = l.target_id
				WHERE l.document_id = d.id AND l.kind = 'ISSUE' AND i.status <> 'DONE'))
		ORDER BY d.id`, conversation)
	if err != nil {
		return err
	}
	var plans []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return finishRows(rows, "scan home plans", err)
		}
		plans = append(plans, key)
	}
	if err := finishRows(rows, "read home plans", rows.Err()); err != nil {
		return err
	}
	if len(plans) > 0 {
		return store.PlanHomeError{Plans: plans}
	}
	return nil
}

// newHomeConversation starts the direct conversation of a plan's home, named
// after the plan.
func newHomeConversation(ctx context.Context, db *gorm.DB, plan models.Document, agent string, now time.Time) (models.Conversation, error) {
	title := strings.Join(strings.Fields(plan.Key+" · "+plan.Title), " ")
	if utf8.RuneCountInString(title) > homeTitleRunes {
		title = strings.TrimSpace(string([]rune(title)[:homeTitleRunes-1])) + "…"
	}
	project := plan.ProjectID
	conversation := models.Conversation{Type: models.ConversationTypeAgent, RefID: agent, ProjectID: &project,
		Metadata: models.ConversationMetadata{Title: title, TitleSource: models.TitleSourceManual}, CreatedAt: now, UpdatedAt: now}
	err := conversation.Create(db.WithContext(ctx))
	return conversation, err
}

// newHomeIfTaken returns a new home for plan when the conversation it was
// written in is already another plan's home, and nil otherwise.
func newHomeIfTaken(ctx context.Context, db *gorm.DB, plan models.Document, written int64, now time.Time) (*models.Conversation, error) {
	taken, err := models.NewDocumentQuerySet(ctx, db).ConversationIDEq(written).TypeEq(models.DocumentTypePlan).Count()
	if err != nil || taken == 0 {
		return nil, err
	}
	var first models.Conversation
	if err := models.NewConversationQuerySet(ctx, db).IDEq(written).One(&first); err != nil {
		return nil, missing(err)
	}
	home, err := newHomeConversation(ctx, db, plan, first.RefID, now)
	if err != nil {
		return nil, err
	}
	return &home, nil
}

// homeNote writes a system note about a plan's home. It also keeps a new home
// from being taken for an empty conversation.
func homeNote(ctx context.Context, db *gorm.DB, conversation int64, content string, now time.Time) error {
	note := models.Message{ConversationID: conversation, Type: models.MessageTypeText, SenderType: models.SenderTypeSystem,
		Sender: models.UsernameSystem, Content: content, CreatedAt: now, UpdatedAt: now}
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

// SetPlanHome gives a plan the home conversation home names, links its latest
// revision there and notes the change in the old and the new conversation, in
// one transaction. It changes nothing but the plan's home and version, and
// nothing at all when the plan is already at home there. A stale version is
// store.ErrStale; a target that cannot be the home, store.HomeRefusedError.
func (s *Store) SetPlanHome(ctx context.Context, home api.SetHome) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var plan models.Document
		if err := models.NewDocumentQuerySet(ctx, db).IDEq(home.DocumentID).One(&plan); err != nil {
			return missing(err)
		}
		if plan.Type != models.DocumentTypePlan {
			return store.HomeRefusedError{Reason: plan.Key + " is not a plan"}
		}
		if plan.Version != home.Version {
			return store.ErrStale
		}
		var current int64
		if plan.ConversationID != nil {
			current = *plan.ConversationID
		}
		if current != 0 && home.ConversationID == current {
			return nil
		}
		now := time.Now().UTC()
		target, err := homeTarget(ctx, db, plan, home, current, now)
		if err != nil {
			return err
		}
		updated := models.NewDocumentQuerySet(ctx, db).IDEq(plan.ID).VersionEq(plan.Version).GetUpdater().
			SetConversationID(&target).SetVersion(plan.Version + 1).SetUpdatedAt(now)
		if err := singleUpdate(updated.UpdateNum()); err != nil {
			return err
		}
		if err := linkConversation(ctx, db, plan.ID, plan.Revision, target, now); err != nil {
			return err
		}
		if current != 0 {
			left := plan.Key + " (" + plan.Title + ") has another conversation now: its plan notes and follow-ups arrive there. This conversation keeps its history."
			if err := homeNote(ctx, db, current, left, now); err != nil {
				return err
			}
		}
		arrived := "This is now the conversation of " + plan.Key + " (" + plan.Title + "): its plan notes and follow-ups arrive here. No earlier history was copied; read the plan and `antra documents status " + plan.Key + "`."
		return homeNote(ctx, db, target, arrived, now)
	})
}

// homeTarget checks the existing conversation the Owner chose, or starts the
// new one, and returns its id.
func homeTarget(ctx context.Context, db *gorm.DB, plan models.Document, home api.SetHome, current int64, now time.Time) (int64, error) {
	if home.ConversationID == 0 {
		agent := home.AgentID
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
			return 0, store.HomeRefusedError{Reason: "choose the Lead the new conversation is with"}
		}
		lead, err := activeLead(ctx, db, agent)
		if err != nil {
			return 0, err
		}
		if !lead {
			return 0, store.HomeRefusedError{Reason: "the agent is not an active Lead"}
		}
		created, err := newHomeConversation(ctx, db, plan, strconv.FormatInt(agent, 10), now)
		return created.ID, err
	}
	var target models.Conversation
	if err := models.NewConversationQuerySet(ctx, db).IDEq(home.ConversationID).One(&target); err != nil {
		return 0, missing(err)
	}
	if target.Type != models.ConversationTypeAgent {
		return 0, store.HomeRefusedError{Reason: "it is not a direct conversation with an agent"}
	}
	if target.ProjectID == nil || *target.ProjectID != plan.ProjectID {
		return 0, store.HomeRefusedError{Reason: "the conversation is not in the plan's project"}
	}
	if target.Metadata.ArchivedAt != nil {
		return 0, store.HomeRefusedError{Reason: "the conversation is archived"}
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
		return 0, store.HomeRefusedError{Reason: "its agent is not an active Lead"}
	}
	var other []models.Document
	if err := models.NewDocumentQuerySet(ctx, db).ConversationIDEq(target.ID).TypeEq(models.DocumentTypePlan).All(&other); err != nil {
		return 0, err
	}
	// The plan's own home returned above, so every plan found is another one.
	if len(other) > 0 {
		return 0, store.HomeRefusedError{Reason: "it is already the conversation of " + other[0].Key}
	}
	return target.ID, nil
}

// PlanHome describes one conversation as a plan's home: its title, agent and
// whether it is archived.
func (s *Store) PlanHome(ctx context.Context, conversation int64) (api.Conversation, error) {
	found, err := s.linkedConversations(ctx, []models.DocumentLink{{TargetID: conversation}})
	if err != nil {
		return api.Conversation{}, err
	}
	view, ok := found[conversation]
	if !ok {
		return api.Conversation{}, store.ErrMissing
	}
	return view, nil
}

// PlanHomeOptions lists the active Leads and the direct conversations of the
// plan's project that can become its home: not archived, with an active Lead
// and no plan's home.
func (s *Store) PlanHomeOptions(ctx context.Context, documentID int64) (api.HomeOptions, error) {
	options := api.HomeOptions{Leads: []api.Lead{}, Conversations: []api.Conversation{}}
	var plan models.Document
	if err := models.NewDocumentQuerySet(ctx, s.orm).IDEq(documentID).One(&plan); err != nil {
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
			AND NOT EXISTS (SELECT 1 FROM documents d WHERE d.type = 'PLAN' AND d.conversation_id = c.id)
		ORDER BY c.updated_at DESC, c.id DESC`, plan.ProjectID, refs).Scan(&ids).Error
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
