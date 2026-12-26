package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const visibleMessages = `SELECT m.*, coalesce(a.number, 0) AS attempt_number,
	coalesce(json_extract(p.metadata, '$.agent_name'), '') AS sender_name,
	coalesce(p.harness, '') AS sender_harness, coalesce(p.duty, '') AS sender_duty
	FROM conversations c JOIN messages m ON m.conversation_id = c.id
	LEFT JOIN execution_attempts a ON a.id = m.attempt_id
	LEFT JOIN execution_participants p ON p.execution_id = m.execution_id AND p.username = m.sender
	WHERE c.type = 'ISSUE' AND c.ref_id = ?`

func (s *Store) Conversation(ctx context.Context, kind models.ConversationType, refID string, projectID *int64) (models.Conversation, error) {
	return findConversation(ctx, s.orm, kind, refID, projectID)
}

func findConversation(ctx context.Context, db *gorm.DB, kind models.ConversationType, refID string, projectID *int64) (models.Conversation, error) {
	query := models.NewConversationQuerySet(ctx, db).TypeEq(kind).RefIDEq(refID)
	if projectID == nil {
		query = query.ProjectIDIsNull()
	}
	if projectID != nil {
		query = query.ProjectIDEq(*projectID)
	}
	var conversation models.Conversation
	return conversation, missing(query.One(&conversation))
}

func (s *Store) EnsureConversation(ctx context.Context, conversation models.Conversation) (models.Conversation, error) {
	var ensured models.Conversation
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		found, err := findConversation(ctx, db, conversation.Type, conversation.RefID, conversation.ProjectID)
		if err == nil {
			ensured = found
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		if err := requireConversationTargets(ctx, db, conversation); err != nil {
			return err
		}
		now := time.Now().UTC()
		conversation.ID, conversation.CreatedAt, conversation.UpdatedAt = 0, now, now
		ensured = conversation
		return ensured.Create(db.WithContext(ctx))
	})
	return ensured, err
}

// ConversationByID returns one conversation by its ID.
func (s *Store) ConversationByID(ctx context.Context, id int64) (models.Conversation, error) {
	var conversation models.Conversation
	return conversation, missing(models.NewConversationQuerySet(ctx, s.orm).IDEq(id).One(&conversation))
}

// CreateConversation stores a new conversation even when one already exists
// for the same target: a direct agent has as many as the Owner starts.
func (s *Store) CreateConversation(ctx context.Context, conversation models.Conversation) (models.Conversation, error) {
	var created models.Conversation
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		if err := requireConversationTargets(ctx, db, conversation); err != nil {
			return err
		}
		now := time.Now().UTC()
		conversation.ID, conversation.CreatedAt, conversation.UpdatedAt = 0, now, now
		created = conversation
		return created.Create(db.WithContext(ctx))
	})
	return created, err
}

// AgentConversations lists the direct conversations of an agent in one
// project scope (nil for all projects), most recently active first.
func (s *Store) AgentConversations(ctx context.Context, agentID int64, projectID *int64) ([]api.ConversationRow, error) {
	query := `SELECT c.id, c.project_id, c.ref_id, c.type, c.metadata, c.created_at, c.updated_at,
		(SELECT count(*) FROM messages m WHERE m.conversation_id = c.id) AS messages,
		coalesce((SELECT m.content FROM messages m WHERE m.conversation_id = c.id AND m.sender_type = 'HUMAN' ORDER BY m.id LIMIT 1), '') AS first_prompt
		FROM conversations c WHERE c.type = 'AGENT' AND c.ref_id = ? AND `
	arguments := []any{strconv.FormatInt(agentID, 10)}
	if projectID == nil {
		query += `c.project_id IS NULL`
	} else {
		query += `c.project_id = ?`
		arguments = append(arguments, *projectID)
	}
	var rows []api.ConversationRow
	err := s.orm.WithContext(ctx).Raw(query+` ORDER BY c.updated_at DESC, c.id DESC`, arguments...).Scan(&rows).Error
	return rows, err
}

func requireConversationTargets(ctx context.Context, db *gorm.DB, conversation models.Conversation) error {
	if conversation.ProjectID != nil {
		count, err := models.NewProjectQuerySet(ctx, db).IDEq(*conversation.ProjectID).Count()
		if err != nil {
			return err
		}
		if count == 0 {
			return store.ErrMissing
		}
	}
	if conversation.Type == models.ConversationTypeHarness {
		return nil
	}
	id, err := strconv.ParseInt(conversation.RefID, 10, 64)
	if err != nil {
		return store.ErrMissing
	}
	var count int64
	if conversation.Type == models.ConversationTypeIssue {
		count, err = models.NewIssueQuerySet(ctx, db).IDEq(id).Count()
	}
	if conversation.Type == models.ConversationTypeAgent {
		count, err = models.NewAgentQuerySet(ctx, db).IDEq(id).Count()
	}
	if err != nil {
		return err
	}
	if count == 0 {
		return store.ErrMissing
	}
	return nil
}

// DeleteAgentConversation deletes only direct agent conversations. Foreign
// keys cascade to their messages and associated chat usage in the same statement.
// The primary one of an unfinished objective is refused with a
// store.PrimaryConversationError.
func (s *Store) DeleteAgentConversation(ctx context.Context, id int64) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := refuseUnfinishedObjective(ctx, tx, id); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ? AND type = 'AGENT'`, id)
		if err != nil {
			return err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if rows != 1 {
			return store.ErrMissing
		}
		return nil
	})
}

// ArchiveConversation saves the metadata of a conversation being archived,
// unless it is the primary one of an unfinished objective (a
// store.PrimaryConversationError).
func (s *Store) ArchiveConversation(ctx context.Context, id int64, metadata models.ConversationMetadata) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := refuseUnfinishedObjective(ctx, tx, id); err != nil {
			return err
		}
		return saveConversationMetadata(ctx, bind(tx), id, metadata)
	})
}

func (s *Store) SaveConversationMetadata(ctx context.Context, id int64, metadata models.ConversationMetadata) error {
	return saveConversationMetadata(ctx, s.orm, id, metadata)
}

func saveConversationMetadata(ctx context.Context, db *gorm.DB, id int64, metadata models.ConversationMetadata) error {
	conversation := models.Conversation{ID: id, Metadata: metadata, UpdatedAt: time.Now().UTC()}
	result := db.WithContext(ctx).Model(&conversation).Select([]string{"metadata", "updated_at"}).Updates(&conversation)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) IssueMessages(ctx context.Context, query api.ConversationQuery) ([]api.Message, bool, error) {
	var newestFirst []api.Message
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM (`+visibleMessages+`) WHERE (?2 = 0 OR attempt_number = ?2) AND (?3 = 0 OR id < ?3)
		ORDER BY id DESC LIMIT ?4`, strconv.FormatInt(query.IssueID, 10), query.AttemptNumber, query.BeforeID, query.Limit+1).Scan(&newestFirst).Error
	if err != nil {
		return nil, false, err
	}
	hasMore := len(newestFirst) > query.Limit
	if hasMore {
		newestFirst = newestFirst[:query.Limit]
	}
	slices.Reverse(newestFirst)
	return newestFirst, hasMore, nil
}

func (s *Store) ExecutionConversation(ctx context.Context, executionID int64) (models.Conversation, error) {
	var conversation models.Conversation
	err := s.orm.WithContext(ctx).Raw(`SELECT c.* FROM executions e
		JOIN conversations c ON c.type = 'ISSUE' AND c.ref_id = CAST(e.issue_id AS TEXT) AND c.project_id IS NULL
		WHERE e.id = ?`, executionID).Scan(&conversation).Error
	if err == nil && conversation.ID == 0 {
		err = store.ErrMissing
	}
	return conversation, err
}

func (s *Store) IssueAttempts(ctx context.Context, issueID int64) ([]api.Attempt, error) {
	var attempts []api.Attempt
	err := s.orm.WithContext(ctx).Raw(`SELECT attempt_number AS number, count(*) AS messages, max(id) AS last_message_id
		FROM (`+visibleMessages+`) GROUP BY attempt_number ORDER BY attempt_number`, strconv.FormatInt(issueID, 10)).Scan(&attempts).Error
	return attempts, err
}

func (s *Store) SetMessageDeliveries(ctx context.Context, messageID int64, deliveries []models.MessageDelivery) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var message models.Message
		if err := models.NewMessageQuerySet(ctx, db).IDEq(messageID).One(&message); err != nil {
			return missing(err)
		}
		for _, delivery := range deliveries {
			if !slices.Contains([]models.MessageDeliveryStatus{models.MessageDeliveryQueued, models.MessageDeliveryDelivered, models.MessageDeliveryFailed}, delivery.Status) {
				return store.ErrStale
			}
			index := slices.IndexFunc(message.Metadata.Deliveries, func(stored models.MessageDelivery) bool { return stored.Recipient == delivery.Recipient })
			if index < 0 {
				message.Metadata.Deliveries = append(message.Metadata.Deliveries, delivery)
				continue
			}
			message.Metadata.Deliveries[index] = delivery
		}
		message.UpdatedAt = time.Now().UTC()
		return db.WithContext(ctx).Model(&message).Select([]string{"metadata", "updated_at"}).Updates(&message).Error
	})
}
