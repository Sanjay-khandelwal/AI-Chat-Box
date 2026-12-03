package mcpaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	domain "ai-chat-box/internal/domain/mcpaccess"
)

type Service interface {
	Get(context.Context, string) (domain.Configuration, error)
	RotateToken(context.Context, string) (string, error)
	ResolveUserID(context.Context, string) (string, error)
	Delete(context.Context, string) error
}

type service struct {
	repository domain.Repository
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository) Service {
	return &service{repository: repository}
}

func (service *service) Get(ctx context.Context, userID string) (domain.Configuration, error) {
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	configuration, err := service.repository.Get(ctx, userID)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("load MCP access settings: %w", err)
	}
	return configuration, nil
}

func (service *service) RotateToken(ctx context.Context, userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", domain.ErrUserNotFound
	}
	randomValue := make([]byte, 32)
	if _, err := rand.Read(randomValue); err != nil {
		return "", fmt.Errorf("generate MCP access token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(randomValue)
	if err := service.repository.SaveTokenHash(ctx, userID, hashToken(token)); err != nil {
		return "", fmt.Errorf("save MCP access token: %w", err)
	}
	return token, nil
}

func (service *service) ResolveUserID(ctx context.Context, token string) (string, error) {
	value, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(value) != 32 {
		return "", domain.ErrInvalidToken
	}
	userID, err := service.repository.ResolveUserID(ctx, hashToken(token))
	if err != nil {
		return "", fmt.Errorf("resolve MCP access token: %w", err)
	}
	return userID, nil
}

func (service *service) Delete(ctx context.Context, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrUserNotFound
	}
	if err := service.repository.Delete(ctx, userID); err != nil {
		return fmt.Errorf("delete MCP access token: %w", err)
	}
	return nil
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}
