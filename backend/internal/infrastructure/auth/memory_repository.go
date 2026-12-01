package auth

import (
	"context"
	"sync"
	"time"

	domain "ai-chat-box/internal/domain/auth"
)

type MemoryRepository struct {
	mu       sync.RWMutex
	users    []domain.User
	sessions []domain.Session
}

var _ domain.Repository = (*MemoryRepository)(nil)

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{}
}

func (repository *MemoryRepository) CreateUser(ctx context.Context, user domain.User) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for _, existing := range repository.users {
		if existing.Email == user.Email {
			return domain.ErrEmailTaken
		}
	}
	repository.users = append(repository.users, user)
	return nil
}

func (repository *MemoryRepository) FindUserByEmail(ctx context.Context, email string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	repository.mu.RLock()
	defer repository.mu.RUnlock()

	for _, user := range repository.users {
		if user.Email == email {
			return user, nil
		}
	}
	return domain.User{}, domain.ErrInvalidCredentials
}

func (repository *MemoryRepository) CreateSession(ctx context.Context, session domain.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	userExists := false
	for _, user := range repository.users {
		if user.ID == session.UserID {
			userExists = true
			break
		}
	}
	if !userExists {
		return domain.ErrUserNotFound
	}
	repository.removeExpiredSessions(session.CreatedAt)
	for _, existing := range repository.sessions {
		if existing.TokenHash == session.TokenHash {
			return domain.ErrInvalidSession
		}
	}
	repository.sessions = append(repository.sessions, session)
	return nil
}

func (repository *MemoryRepository) FindUserBySession(
	ctx context.Context,
	tokenHash string,
	now time.Time,
) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for index, session := range repository.sessions {
		if session.TokenHash != tokenHash {
			continue
		}
		if !session.ExpiresAt.After(now) {
			repository.sessions = append(repository.sessions[:index], repository.sessions[index+1:]...)
			return domain.User{}, domain.ErrInvalidSession
		}
		for _, user := range repository.users {
			if user.ID == session.UserID {
				return user, nil
			}
		}
		return domain.User{}, domain.ErrInvalidSession
	}
	return domain.User{}, domain.ErrInvalidSession
}

func (repository *MemoryRepository) DeleteSession(ctx context.Context, tokenHash string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for index, session := range repository.sessions {
		if session.TokenHash == tokenHash {
			repository.sessions = append(repository.sessions[:index], repository.sessions[index+1:]...)
			break
		}
	}
	return nil
}

func (repository *MemoryRepository) removeExpiredSessions(now time.Time) {
	active := repository.sessions[:0]
	for _, session := range repository.sessions {
		if session.ExpiresAt.After(now) {
			active = append(active, session)
		}
	}
	repository.sessions = active
}
