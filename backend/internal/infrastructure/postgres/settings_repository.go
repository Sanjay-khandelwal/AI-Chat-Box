package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	domain "ai-chat-box/internal/domain/settings"
)

type SettingsRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*SettingsRepository)(nil)

func NewSettingsRepository(database *sql.DB) *SettingsRepository {
	return &SettingsRepository{database: database}
}

func (repository *SettingsRepository) Get(ctx context.Context, userID string) (domain.Configuration, error) {
	var systemPrompt sql.NullString
	err := repository.database.QueryRowContext(ctx, `
		SELECT system_prompt
		FROM users
		WHERE id = $1::uuid`,
		userID,
	).Scan(&systemPrompt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("query user system prompt: %w", err)
	}
	return domain.Configuration{SystemPrompt: systemPrompt.String}, nil
}

func (repository *SettingsRepository) Set(
	ctx context.Context,
	userID string,
	systemPrompt string,
) (domain.Configuration, error) {
	result, err := repository.database.ExecContext(ctx, `
		UPDATE users
		SET system_prompt = $2
		WHERE id = $1::uuid`,
		userID,
		systemPrompt,
	)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("update user system prompt: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("check updated user: %w", err)
	}
	if affected == 0 {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	return domain.Configuration{SystemPrompt: systemPrompt}, nil
}
