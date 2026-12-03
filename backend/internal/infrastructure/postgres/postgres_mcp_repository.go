package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	domain "ai-chat-box/internal/domain/postgresmcp"
)

type PostgresMCPRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*PostgresMCPRepository)(nil)

func NewPostgresMCPRepository(database *sql.DB) *PostgresMCPRepository {
	return &PostgresMCPRepository{database: database}
}

func (repository *PostgresMCPRepository) Get(
	ctx context.Context,
	userID string,
) (domain.Configuration, error) {
	var connected bool
	err := repository.database.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM postgres_mcp_connections
			WHERE user_id = $1::uuid
		)`,
		userID,
	).Scan(&connected)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("query PostgreSQL MCP settings: %w", err)
	}
	return domain.Configuration{Connected: connected, TokenConfigured: connected}, nil
}

func (repository *PostgresMCPRepository) SetConnection(
	ctx context.Context,
	userID string,
	ciphertext []byte,
	tokenHash string,
) (bool, error) {
	var tokenCreated bool
	err := repository.database.QueryRowContext(ctx, `
		INSERT INTO postgres_mcp_connections (user_id, connection_ciphertext, token_hash)
		VALUES ($1::uuid, $2, $3)
		ON CONFLICT (user_id) DO UPDATE
		SET connection_ciphertext = EXCLUDED.connection_ciphertext,
		    token_hash = COALESCE(postgres_mcp_connections.token_hash, EXCLUDED.token_hash),
		    updated_at = NOW()
		RETURNING token_hash = $3`,
		userID, ciphertext, tokenHash,
	).Scan(&tokenCreated)
	if err != nil {
		return false, fmt.Errorf("save PostgreSQL MCP connection: %w", err)
	}
	return tokenCreated, nil
}

func (repository *PostgresMCPRepository) RotateToken(
	ctx context.Context,
	userID string,
	tokenHash string,
) error {
	result, err := repository.database.ExecContext(ctx, `
		UPDATE postgres_mcp_connections
		SET token_hash = $2,
		    updated_at = NOW()
		WHERE user_id = $1::uuid`,
		userID, tokenHash,
	)
	if err != nil {
		return fmt.Errorf("update PostgreSQL MCP token: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check rotated PostgreSQL MCP token: %w", err)
	}
	if affected > 0 {
		return nil
	}
	return domain.ErrConnectionMissing
}

func (repository *PostgresMCPRepository) Delete(ctx context.Context, userID string) error {
	if _, err := repository.database.ExecContext(ctx, `
		DELETE FROM postgres_mcp_connections WHERE user_id = $1::uuid`,
		userID,
	); err != nil {
		return fmt.Errorf("delete PostgreSQL MCP settings: %w", err)
	}
	return nil
}

func (repository *PostgresMCPRepository) ResolveConnection(
	ctx context.Context,
	tokenHash string,
) ([]byte, error) {
	var ciphertext []byte
	err := repository.database.QueryRowContext(ctx, `
		SELECT connection_ciphertext
		FROM postgres_mcp_connections
		WHERE token_hash = $1`,
		tokenHash,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrInvalidToken
	}
	if err != nil {
		return nil, fmt.Errorf("resolve PostgreSQL MCP connection: %w", err)
	}
	return ciphertext, nil
}

func (repository *PostgresMCPRepository) ResolveUserID(
	ctx context.Context,
	tokenHash string,
) (string, error) {
	var userID string
	err := repository.database.QueryRowContext(ctx, `
		SELECT user_id::text
		FROM postgres_mcp_connections
		WHERE token_hash = $1`,
		tokenHash,
	).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domain.ErrInvalidToken
	}
	if err != nil {
		return "", fmt.Errorf("resolve PostgreSQL MCP token owner: %w", err)
	}
	return userID, nil
}

func (repository *PostgresMCPRepository) ResolveConnectionForUser(
	ctx context.Context,
	userID string,
) ([]byte, error) {
	var ciphertext []byte
	err := repository.database.QueryRowContext(ctx, `
		SELECT connection_ciphertext
		FROM postgres_mcp_connections
		WHERE user_id = $1::uuid`,
		userID,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrConnectionMissing
	}
	if err != nil {
		return nil, fmt.Errorf("resolve PostgreSQL MCP connection for user: %w", err)
	}
	return ciphertext, nil
}
