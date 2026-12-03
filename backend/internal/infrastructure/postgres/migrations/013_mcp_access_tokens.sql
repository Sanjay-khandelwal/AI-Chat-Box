-- +goose Up
CREATE TABLE mcp_access_tokens (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    token_hash CHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT mcp_access_token_hash_length CHECK (char_length(token_hash) = 64)
);

-- +goose Down
DROP TABLE IF EXISTS mcp_access_tokens;
