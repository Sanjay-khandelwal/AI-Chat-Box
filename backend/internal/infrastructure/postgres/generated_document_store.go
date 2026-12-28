package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"ai-chat-box/internal/domain/llm"
)

type GeneratedDocumentStore struct {
	database *sql.DB
}

var _ llm.GeneratedDocumentStore = (*GeneratedDocumentStore)(nil)

func NewGeneratedDocumentStore(database *sql.DB) *GeneratedDocumentStore {
	return &GeneratedDocumentStore{database: database}
}

func (store *GeneratedDocumentStore) Save(
	ctx context.Context,
	ownerID string,
	conversationID string,
	document llm.GeneratedDocument,
) error {
	if ownerID == "" || document.ID == "" || len(document.Data) == 0 {
		return errors.New("owner and complete generated document are required")
	}
	var conversationValue any
	if conversationID != "" {
		conversationValue = conversationID
	}
	result, err := store.database.ExecContext(ctx, `
		INSERT INTO generated_documents (
			id, owner_id, conversation_id, name, format, content_type, content
		)
		SELECT $1, $2, $3::uuid, $4, $5, $6, $7
		WHERE $3::uuid IS NULL OR EXISTS (
			SELECT 1 FROM conversations WHERE id = $3::uuid AND user_id = $2
		)`,
		document.ID,
		ownerID,
		conversationValue,
		document.Name,
		document.Format,
		document.ContentType,
		document.Data,
	)
	if err != nil {
		return fmt.Errorf("insert generated document: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check generated document insert: %w", err)
	}
	if affected == 0 {
		return errors.New("generated document conversation does not belong to owner")
	}
	return nil
}

func (store *GeneratedDocumentStore) Get(
	ctx context.Context,
	ownerID, id string,
) (llm.GeneratedDocument, error) {
	var document llm.GeneratedDocument
	var conversationID sql.NullString
	err := store.database.QueryRowContext(ctx, `
		SELECT id, conversation_id, name, format, content_type, content
		FROM generated_documents
		WHERE owner_id = $1 AND id = $2`,
		ownerID,
		id,
	).Scan(
		&document.ID,
		&conversationID,
		&document.Name,
		&document.Format,
		&document.ContentType,
		&document.Data,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return llm.GeneratedDocument{}, llm.ErrGeneratedDocumentNotFound
	}
	if err != nil {
		return llm.GeneratedDocument{}, fmt.Errorf("query generated document: %w", err)
	}
	if conversationID.Valid {
		document.ConversationID = conversationID.String
	}
	return document, nil
}
