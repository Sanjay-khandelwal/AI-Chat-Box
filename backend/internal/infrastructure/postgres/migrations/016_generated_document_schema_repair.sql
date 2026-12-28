-- +goose Up
CREATE TABLE IF NOT EXISTS generated_documents (
    id CHAR(32) PRIMARY KEY,
    owner_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES conversations (id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    format TEXT NOT NULL CHECK (format IN ('docx', 'pdf', 'md')),
    content_type TEXT NOT NULL,
    content BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS generated_documents_owner_created_idx
    ON generated_documents (owner_id, created_at DESC);

ALTER TABLE generated_documents
    ADD COLUMN IF NOT EXISTS conversation_id UUID REFERENCES conversations (id) ON DELETE CASCADE;

ALTER TABLE messages
    ADD COLUMN IF NOT EXISTS generated_documents JSONB NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
SELECT 1;
