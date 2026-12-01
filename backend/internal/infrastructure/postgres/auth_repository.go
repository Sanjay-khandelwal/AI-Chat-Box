package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	domain "ai-chat-box/internal/domain/auth"
	"ai-chat-box/internal/util"
)

type AuthRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*AuthRepository)(nil)

func NewAuthRepository(database *sql.DB) *AuthRepository {
	return &AuthRepository{database: database}
}

func (repository *AuthRepository) CreateUserWithSession(
	ctx context.Context,
	user domain.User,
	session domain.Session,
) (domain.User, error) {
	err := util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO users (email, password_hash, created_at)
			VALUES ($1, $2, $3)
			RETURNING id`,
			user.Email, user.PasswordHash, user.CreatedAt,
		).Scan(&user.ID); err != nil {
			return fmt.Errorf("insert user: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO credit_periods (user_id, period_start, allowance_units)
			VALUES ($1, $2, $3)`,
			user.ID, monthStart(user.CreatedAt), monthlyAllowance,
		); err != nil {
			return fmt.Errorf("grant initial monthly credits: %w", err)
		}
		session.UserID = user.ID
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO sessions (token_hash, user_id, created_at, expires_at)
			VALUES ($1, $2, $3, $4)`,
			session.TokenHash, session.UserID, session.CreatedAt, session.ExpiresAt,
		); err != nil {
			return fmt.Errorf("insert registration session: %w", err)
		}
		return nil
	})
	switch {
	case isPostgresConstraint(err, "23505", "users_email_key"):
		return domain.User{}, domain.ErrEmailTaken
	case isPostgresConstraint(err, "23503", "sessions_user_id_fkey"):
		return domain.User{}, domain.ErrUserNotFound
	case isPostgresConstraint(err, "23505", "sessions_pkey"):
		return domain.User{}, domain.ErrInvalidSession
	case err != nil:
		return domain.User{}, fmt.Errorf("create user and session: %w", err)
	default:
		return user, nil
	}
}

func (repository *AuthRepository) FindUserByEmail(ctx context.Context, email string) (domain.User, error) {
	var user domain.User
	err := repository.database.QueryRowContext(ctx, `
		SELECT id, email, password_hash, created_at
		FROM users
		WHERE email = $1`, email,
	).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("query user by email: %w", err)
	}
	return user, nil
}

func (repository *AuthRepository) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := repository.database.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, user_id, created_at, expires_at)
		VALUES ($1, $2, $3, $4)`,
		session.TokenHash, session.UserID, session.CreatedAt, session.ExpiresAt,
	)
	switch {
	case isPostgresConstraint(err, "23503", "sessions_user_id_fkey"):
		return domain.ErrUserNotFound
	case isPostgresConstraint(err, "23505", "sessions_pkey"):
		return domain.ErrInvalidSession
	case err != nil:
		return fmt.Errorf("insert session: %w", err)
	default:
		return nil
	}
}

func (repository *AuthRepository) FindUserBySession(
	ctx context.Context,
	tokenHash string,
	now time.Time,
) (domain.User, error) {
	var user domain.User
	err := repository.database.QueryRowContext(ctx, `
		SELECT users.id, users.email, users.password_hash, users.created_at
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = $1 AND sessions.expires_at > $2`,
		tokenHash, now,
	).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, domain.ErrInvalidSession
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("query user by session: %w", err)
	}
	return user, nil
}

func (repository *AuthRepository) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := repository.database.ExecContext(
		ctx,
		"DELETE FROM sessions WHERE token_hash = $1",
		tokenHash,
	); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}
