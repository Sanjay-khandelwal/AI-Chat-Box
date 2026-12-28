package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	domain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/util"
)

type ConversationRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*ConversationRepository)(nil)

func NewConversationRepository(database *sql.DB) *ConversationRepository {
	return &ConversationRepository{database: database}
}

func (repository *ConversationRepository) List(ctx context.Context, userID string) ([]domain.Summary, error) {
	if userID == "" {
		return nil, domain.ErrInvalidOwner
	}
	rows, err := repository.database.QueryContext(ctx, `
		SELECT id, title, created_at, updated_at
		FROM conversations
		WHERE user_id = $1
		ORDER BY updated_at DESC, id`, userID)
	if err != nil {
		return nil, fmt.Errorf("query conversations: %w", err)
	}
	defer rows.Close()

	summaries := make([]domain.Summary, 0)
	for rows.Next() {
		var summary domain.Summary
		if err := rows.Scan(&summary.ID, &summary.Title, &summary.CreatedAt, &summary.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan conversation summary: %w", err)
		}
		summaries = append(summaries, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate conversation summaries: %w", err)
	}
	return summaries, nil
}

func (repository *ConversationRepository) Create(
	ctx context.Context,
	conversation domain.Conversation,
) (domain.Conversation, error) {
	if conversation.UserID == "" {
		return domain.Conversation{}, domain.ErrInvalidOwner
	}
	err := util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		var userID string
		err := tx.QueryRowContext(ctx,
			"SELECT id FROM users WHERE id = $1 FOR UPDATE",
			conversation.UserID,
		).Scan(&userID)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrInvalidOwner
		}
		if err != nil {
			return fmt.Errorf("lock conversation owner: %w", err)
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO conversations (user_id, title, created_at, updated_at)
			VALUES ($1, $2, $3, $4)
			RETURNING id`,
			conversation.UserID,
			conversation.Title,
			conversation.CreatedAt,
			conversation.UpdatedAt,
		).Scan(&conversation.ID); err != nil {
			return fmt.Errorf("insert conversation: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM conversations
			WHERE user_id = $1
			  AND id NOT IN (
				SELECT id
				FROM conversations
				WHERE user_id = $1
				ORDER BY updated_at DESC, id
				LIMIT $2
			  )`,
			conversation.UserID, domain.MaxConversations,
		); err != nil {
			return fmt.Errorf("trim user conversations: %w", err)
		}
		return nil
	})
	switch {
	case isPostgresConstraint(err, "23505", "conversations_pkey"):
		return domain.Conversation{}, domain.ErrAlreadyExists
	case isPostgresConstraint(err, "23503", "conversations_user_id_fkey"):
		return domain.Conversation{}, domain.ErrInvalidOwner
	case err != nil:
		return domain.Conversation{}, fmt.Errorf("create conversation: %w", err)
	default:
		return conversation, nil
	}
}

func (repository *ConversationRepository) Get(
	ctx context.Context,
	userID, conversationID string,
) (domain.Conversation, error) {
	if userID == "" {
		return domain.Conversation{}, domain.ErrInvalidOwner
	}
	var conversation domain.Conversation
	err := repository.database.QueryRowContext(ctx, `
		SELECT id, user_id, title, created_at, updated_at
		FROM conversations
		WHERE user_id = $1 AND id = $2`,
		userID, conversationID,
	).Scan(
		&conversation.ID,
		&conversation.UserID,
		&conversation.Title,
		&conversation.CreatedAt,
		&conversation.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Conversation{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("query conversation: %w", err)
	}

	rows, err := repository.database.QueryContext(ctx, `
		SELECT id, role, content, attachments, source_references, generated_documents, incomplete, created_at
		FROM messages
		WHERE conversation_id = $1
		ORDER BY created_at, id`, conversationID)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("query conversation messages: %w", err)
	}
	defer rows.Close()

	conversation.Messages = make([]domain.Message, 0)
	for rows.Next() {
		var message domain.Message
		var attachments, references, documents []byte
		if err := rows.Scan(
			&message.ID,
			&message.Role,
			&message.Content,
			&attachments,
			&references,
			&documents,
			&message.Incomplete,
			&message.CreatedAt,
		); err != nil {
			return domain.Conversation{}, fmt.Errorf("scan conversation message: %w", err)
		}
		if err := json.Unmarshal(attachments, &message.Attachments); err != nil {
			return domain.Conversation{}, fmt.Errorf("decode message attachments: %w", err)
		}
		if err := json.Unmarshal(references, &message.References); err != nil {
			return domain.Conversation{}, fmt.Errorf("decode message references: %w", err)
		}
		if err := json.Unmarshal(documents, &message.Documents); err != nil {
			return domain.Conversation{}, fmt.Errorf("decode generated document references: %w", err)
		}
		conversation.Messages = append(conversation.Messages, message)
	}
	if err := rows.Err(); err != nil {
		return domain.Conversation{}, fmt.Errorf("iterate conversation messages: %w", err)
	}
	return conversation, nil
}

func (repository *ConversationRepository) AppendMessage(
	ctx context.Context,
	userID, conversationID string,
	message domain.Message,
) error {
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	err := util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		var conversation domain.Conversation
		err := tx.QueryRowContext(ctx, `
			SELECT id, user_id, title, created_at, updated_at
			FROM conversations
			WHERE user_id = $1 AND id = $2
			FOR UPDATE`,
			userID, conversationID,
		).Scan(
			&conversation.ID,
			&conversation.UserID,
			&conversation.Title,
			&conversation.CreatedAt,
			&conversation.UpdatedAt,
		)
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock conversation: %w", err)
		}

		var messageCount int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM messages WHERE conversation_id = $1",
			conversationID,
		).Scan(&messageCount); err != nil {
			return fmt.Errorf("count conversation messages: %w", err)
		}
		if messageCount >= domain.MaxMessages {
			return domain.ErrMessageLimit
		}

		if messageCount == 0 && message.Role == domain.UserRole {
			conversation.Title = domain.TitleFromMessage(message.Content)
		}
		conversation.UpdatedAt = message.CreatedAt

		attachments, err := json.Marshal(message.Attachments)
		if err != nil {
			return fmt.Errorf("encode message attachments: %w", err)
		}
		references, err := json.Marshal(message.References)
		if err != nil {
			return fmt.Errorf("encode message references: %w", err)
		}
		documents, err := json.Marshal(message.Documents)
		if err != nil {
			return fmt.Errorf("encode generated document references: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO messages (
				conversation_id, role, content, attachments, source_references,
				generated_documents, incomplete, created_at
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			conversationID,
			message.Role,
			message.Content,
			string(attachments),
			string(references),
			string(documents),
			message.Incomplete,
			message.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert conversation message: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE conversations
			SET title = $1, updated_at = $2
			WHERE id = $3 AND user_id = $4`,
			conversation.Title, conversation.UpdatedAt, conversation.ID, userID,
		); err != nil {
			return fmt.Errorf("update conversation metadata: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("append conversation message: %w", err)
	}
	return nil
}

func (repository *ConversationRepository) Delete(ctx context.Context, userID, conversationID string) error {
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	result, err := repository.database.ExecContext(ctx,
		"DELETE FROM conversations WHERE user_id = $1 AND id = $2",
		userID, conversationID,
	)
	if err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get deleted conversation count: %w", err)
	}
	if rowsAffected == 0 {
		return domain.ErrNotFound
	}
	return nil
}
