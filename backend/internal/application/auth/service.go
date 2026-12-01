package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	domain "ai-chat-box/internal/domain/auth"
	"golang.org/x/crypto/bcrypt"
)

const (
	minPasswordBytes = 8
	maxPasswordBytes = 72
	sessionLifetime  = 7 * 24 * time.Hour
)

type Profile struct {
	ID        string
	Email     string
	CreatedAt time.Time
}

type Service interface {
	Register(context.Context, string, string) (Profile, string, error)
	Login(context.Context, string, string) (Profile, string, error)
	CurrentUser(context.Context, string) (Profile, error)
	Logout(context.Context, string) error
}

type service struct {
	repository domain.Repository
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository) Service {
	return &service{repository: repository}
}

func (service *service) Register(ctx context.Context, email, password string) (Profile, string, error) {
	normalizedEmail, err := normalizeEmail(email)
	if err != nil || !validPassword(password) {
		return Profile{}, "", domain.ErrInvalidInput
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return Profile{}, "", fmt.Errorf("hash password: %w", err)
	}
	id, err := newID()
	if err != nil {
		return Profile{}, "", fmt.Errorf("create user ID: %w", err)
	}
	user := domain.User{
		ID:           id,
		Email:        normalizedEmail,
		PasswordHash: string(passwordHash),
		CreatedAt:    time.Now().UTC(),
	}
	if err := service.repository.CreateUser(ctx, user); err != nil {
		if errors.Is(err, domain.ErrEmailTaken) {
			return Profile{}, "", domain.ErrEmailTaken
		}
		return Profile{}, "", fmt.Errorf("store user: %w", err)
	}
	token, err := service.createSession(ctx, user)
	if err != nil {
		return Profile{}, "", err
	}
	return profile(user), token, nil
}

func (service *service) Login(ctx context.Context, email, password string) (Profile, string, error) {
	normalizedEmail, err := normalizeEmail(email)
	if err != nil || !validPassword(password) {
		return Profile{}, "", domain.ErrInvalidCredentials
	}
	user, err := service.repository.FindUserByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, domain.ErrInvalidCredentials) {
			return Profile{}, "", domain.ErrInvalidCredentials
		}
		return Profile{}, "", fmt.Errorf("find user: %w", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return Profile{}, "", domain.ErrInvalidCredentials
	}
	token, err := service.createSession(ctx, user)
	if err != nil {
		return Profile{}, "", err
	}
	return profile(user), token, nil
}

func (service *service) CurrentUser(ctx context.Context, token string) (Profile, error) {
	if token == "" {
		return Profile{}, domain.ErrInvalidSession
	}
	user, err := service.repository.FindUserBySession(ctx, hashToken(token), time.Now().UTC())
	if err != nil {
		if errors.Is(err, domain.ErrInvalidSession) {
			return Profile{}, domain.ErrInvalidSession
		}
		return Profile{}, fmt.Errorf("find session user: %w", err)
	}
	return profile(user), nil
}

func (service *service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	if err := service.repository.DeleteSession(ctx, hashToken(token)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (service *service) createSession(ctx context.Context, user domain.User) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", fmt.Errorf("create session token: %w", err)
	}
	now := time.Now().UTC()
	session := domain.Session{
		TokenHash: hashToken(token),
		UserID:    user.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(sessionLifetime),
	}
	if err := service.repository.CreateSession(ctx, session); err != nil {
		return "", fmt.Errorf("store session: %w", err)
	}
	return token, nil
}

func profile(user domain.User) Profile {
	return Profile{ID: user.ID, Email: user.Email, CreatedAt: user.CreatedAt}
}

func normalizeEmail(email string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	if len(normalized) > 254 {
		return "", domain.ErrInvalidInput
	}
	address, err := mail.ParseAddress(normalized)
	if err != nil || address.Address != normalized || !strings.Contains(normalized, "@") {
		return "", domain.ErrInvalidInput
	}
	return normalized, nil
}

func validPassword(password string) bool {
	return len(password) >= minPasswordBytes && len(password) <= maxPasswordBytes
}

func newToken() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func newID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(value[:])
	return fmt.Sprintf("%s-%s-%s-%s-%s", encoded[:8], encoded[8:12], encoded[12:16], encoded[16:20], encoded[20:]), nil
}
