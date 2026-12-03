package postgresmcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	domain "ai-chat-box/internal/domain/postgresmcp"
	"ai-chat-box/internal/util"
)

type ConnectionValidator interface {
	Validate(context.Context, string) error
}

type Service interface {
	Get(context.Context, string) (domain.Configuration, error)
	SetConnection(context.Context, string, string) (domain.Configuration, string, error)
	RotateToken(context.Context, string) (string, error)
	Delete(context.Context, string) error
	ResolveConnection(context.Context, string) (string, error)
	ResolveUserID(context.Context, string) (string, error)
	ResolveConnectionForUser(context.Context, string) (string, error)
}

type service struct {
	repository domain.Repository
	validator  ConnectionValidator
	key        []byte
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository, validator ConnectionValidator, encryptionKey []byte) Service {
	return &service{
		repository: repository,
		validator:  validator,
		key:        append([]byte(nil), encryptionKey...),
	}
}

func (service *service) Get(ctx context.Context, userID string) (domain.Configuration, error) {
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	configuration, err := service.repository.Get(ctx, userID)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("load PostgreSQL MCP settings: %w", err)
	}
	return configuration, nil
}

func (service *service) SetConnection(
	ctx context.Context,
	userID string,
	connectionURL string,
) (domain.Configuration, string, error) {
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, "", domain.ErrUserNotFound
	}
	connectionURL = strings.TrimSpace(connectionURL)
	if err := validateConnectionURL(connectionURL); err != nil {
		return domain.Configuration{}, "", err
	}
	if len(service.key) != 32 {
		return domain.Configuration{}, "", domain.ErrUnavailable
	}
	if service.validator == nil {
		return domain.Configuration{}, "", domain.ErrUnavailable
	}
	if err := service.validator.Validate(ctx, connectionURL); err != nil {
		return domain.Configuration{}, "", domain.ErrConnectionFailed
	}
	ciphertext, err := util.EncryptSecret(service.key, []byte(connectionURL))
	if err != nil {
		return domain.Configuration{}, "", err
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return domain.Configuration{}, "", err
	}
	tokenCreated, err := service.repository.SetConnection(ctx, userID, ciphertext, tokenHash)
	if err != nil {
		return domain.Configuration{}, "", fmt.Errorf("save PostgreSQL MCP connection: %w", err)
	}
	if !tokenCreated {
		token = ""
	}
	return domain.Configuration{Connected: true, TokenConfigured: true}, token, nil
}

func (service *service) RotateToken(ctx context.Context, userID string) (string, error) {
	if strings.TrimSpace(userID) == "" {
		return "", domain.ErrUserNotFound
	}
	token, tokenHash, err := newToken()
	if err != nil {
		return "", err
	}
	if err := service.repository.RotateToken(ctx, userID, tokenHash); err != nil {
		return "", fmt.Errorf("rotate PostgreSQL MCP token: %w", err)
	}
	return token, nil
}

func (service *service) Delete(ctx context.Context, userID string) error {
	if strings.TrimSpace(userID) == "" {
		return domain.ErrUserNotFound
	}
	if err := service.repository.Delete(ctx, userID); err != nil {
		return fmt.Errorf("delete PostgreSQL MCP settings: %w", err)
	}
	return nil
}

func (service *service) ResolveConnection(ctx context.Context, token string) (string, error) {
	if len(service.key) != 32 {
		return "", domain.ErrUnavailable
	}
	if !validToken(token) {
		return "", domain.ErrInvalidToken
	}
	tokenHash := hashToken(token)
	ciphertext, err := service.repository.ResolveConnection(ctx, tokenHash)
	if err != nil {
		return "", fmt.Errorf("resolve PostgreSQL MCP token: %w", err)
	}
	plaintext, err := util.DecryptSecret(service.key, ciphertext)
	if err != nil {
		return "", fmt.Errorf("decrypt PostgreSQL MCP connection: %w", err)
	}
	return string(plaintext), nil
}

func (service *service) ResolveUserID(ctx context.Context, token string) (string, error) {
	if !validToken(token) {
		return "", domain.ErrInvalidToken
	}
	resolver, ok := service.repository.(interface {
		ResolveUserID(context.Context, string) (string, error)
	})
	if !ok {
		return "", domain.ErrUnavailable
	}
	userID, err := resolver.ResolveUserID(ctx, hashToken(token))
	if err != nil {
		return "", fmt.Errorf("resolve PostgreSQL MCP token owner: %w", err)
	}
	return userID, nil
}

func (service *service) ResolveConnectionForUser(ctx context.Context, userID string) (string, error) {
	if len(service.key) != 32 {
		return "", domain.ErrUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return "", domain.ErrUserNotFound
	}
	ciphertext, err := service.repository.ResolveConnectionForUser(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("resolve PostgreSQL MCP connection for user: %w", err)
	}
	plaintext, err := util.DecryptSecret(service.key, ciphertext)
	if err != nil {
		return "", fmt.Errorf("decrypt PostgreSQL MCP connection: %w", err)
	}
	return string(plaintext), nil
}

func validateConnectionURL(connectionURL string) error {
	if connectionURL == "" || len(connectionURL) > 4096 || strings.ContainsAny(connectionURL, "\r\n") {
		return domain.ErrInvalidConnection
	}
	parsed, err := url.Parse(connectionURL)
	if err != nil || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") ||
		parsed.Hostname() == "" || parsed.User == nil || parsed.User.Username() == "" {
		return domain.ErrInvalidConnection
	}
	return nil
}

func newToken() (string, string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", "", fmt.Errorf("generate PostgreSQL MCP token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(value)
	return token, hashToken(token), nil
}

func validToken(token string) bool {
	value, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(value) == 32
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}
