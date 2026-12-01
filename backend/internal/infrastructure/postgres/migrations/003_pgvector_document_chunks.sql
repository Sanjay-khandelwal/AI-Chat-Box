-- +goose Up
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE document_chunks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID REFERENCES conversations (id) ON DELETE CASCADE,
    document_name TEXT NOT NULL,
    location TEXT NOT NULL,
    chunk_index INTEGER NOT NULL CHECK (chunk_index >= 0),
    chunk_text TEXT NOT NULL,
    embedding vector(768) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (conversation_id, document_name, chunk_index)
);

CREATE INDEX document_chunks_embedding_idx
    ON document_chunks
    USING hnsw (embedding vector_cosine_ops);

CREATE INDEX document_chunks_conversation_idx
    ON document_chunks (conversation_id, created_at);

-- +goose Down
DROP TABLE document_chunks;
DROP EXTENSION IF EXISTS vector;
