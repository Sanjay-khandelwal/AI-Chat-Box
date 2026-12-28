package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	domain "ai-chat-box/internal/domain/mcpaccess"
)

type MCPAccessRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*MCPAccessRepository)(nil)

func NewMCPAccessRepository(database *sql.DB) *MCPAccessRepository {
	return &MCPAccessRepository{database: database}
}

func (repository *MCPAccessRepository) Get(
	ctx context.Context,
	userID string,
) (domain.Configuration, error) {
	var configured bool
	if err := repository.database.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM mcp_access_tokens WHERE user_id = $1::uuid
		)`,
		userID,
	).Scan(&configured); err != nil {
		return domain.Configuration{}, fmt.Errorf("query MCP access settings: %w", err)
	}
	return domain.Configuration{TokenConfigured: configured}, nil
}

func (repository *MCPAccessRepository) SaveTokenHash(
	ctx context.Context,
	userID string,
	tokenHash string,
) error {
	if _, err := repository.database.ExecContext(ctx, `
		INSERT INTO mcp_access_tokens (user_id, token_hash)
		VALUES ($1::uuid, $2)
		ON CONFLICT (user_id) DO UPDATE
		SET token_hash = EXCLUDED.token_hash,
		    updated_at = NOW()`,
		userID, tokenHash,
	); err != nil {
		return fmt.Errorf("save MCP access token hash: %w", err)
	}
	return nil
}

func (repository *MCPAccessRepository) ResolveUserID(
	ctx context.Context,
	tokenHash string,
) (string, error) {
	var userID string
	err := repository.database.QueryRowContext(ctx, `
		SELECT user_id::text
		FROM mcp_access_tokens
		WHERE token_hash = $1`,
		tokenHash,
	).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrInvalidToken
	}
	if err != nil {
		return "", fmt.Errorf("query MCP access token: %w", err)
	}
	return userID, nil
}

func (repository *MCPAccessRepository) Delete(ctx context.Context, userID string) error {
	if _, err := repository.database.ExecContext(ctx, `
		DELETE FROM mcp_access_tokens WHERE user_id = $1::uuid`,
		userID,
	); err != nil {
		return fmt.Errorf("delete MCP access token: %w", err)
	}
	return nil
}
