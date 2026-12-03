-- +goose Up
CREATE TABLE postgres_mcp_connections (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    connection_ciphertext BYTEA NOT NULL,
    token_hash CHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT postgres_mcp_token_hash_length CHECK (char_length(token_hash) = 64)
);

-- +goose Down
DROP TABLE IF EXISTS postgres_mcp_connections;
