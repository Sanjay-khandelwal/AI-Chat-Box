-- +goose Up
CREATE TABLE generated_documents (
    id CHAR(32) PRIMARY KEY,
    owner_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    format TEXT NOT NULL CHECK (format IN ('docx', 'pdf', 'md')),
    content_type TEXT NOT NULL,
    content BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX generated_documents_owner_created_idx
    ON generated_documents (owner_id, created_at DESC);

ALTER TABLE messages
    ADD COLUMN generated_documents JSONB NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE messages DROP COLUMN generated_documents;
DROP TABLE generated_documents;
