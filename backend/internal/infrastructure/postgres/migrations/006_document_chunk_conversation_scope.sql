-- +goose Up
CREATE INDEX IF NOT EXISTS document_chunks_owner_conversation_idx
    ON document_chunks (owner_id, conversation_id, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS document_chunks_owner_conversation_idx;
