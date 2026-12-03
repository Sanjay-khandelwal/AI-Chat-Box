package mcpaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	domain "ai-chat-box/internal/domain/mcpaccess"
)

type fakeMCPAccessRepository struct {
	userID    string
	tokenHash string
}

func (repository *fakeMCPAccessRepository) Get(context.Context, string) (domain.Configuration, error) {
	return domain.Configuration{TokenConfigured: repository.tokenHash != ""}, nil
}

func (repository *fakeMCPAccessRepository) SaveTokenHash(
	_ context.Context,
	userID string,
	tokenHash string,
) error {
	repository.userID = userID
	repository.tokenHash = tokenHash
	return nil
}

func (repository *fakeMCPAccessRepository) ResolveUserID(
	_ context.Context,
	tokenHash string,
) (string, error) {
	if tokenHash != repository.tokenHash {
		return "", domain.ErrInvalidToken
	}
	return repository.userID, nil
}

func (repository *fakeMCPAccessRepository) Delete(context.Context, string) error {
	repository.tokenHash = ""
	return nil
}

func TestRotateTokenStoresOnlyHashAndResolvesUser(t *testing.T) {
	repository := &fakeMCPAccessRepository{}
	service := NewService(repository)
	token, err := service.RotateToken(context.Background(), "user-123")
	if err != nil {
		t.Fatalf("RotateToken() error = %v", err)
	}
	hash := sha256.Sum256([]byte(token))
	if repository.tokenHash != hex.EncodeToString(hash[:]) {
		t.Fatal("repository did not store only the token hash")
	}
	userID, err := service.ResolveUserID(context.Background(), token)
	if err != nil || userID != "user-123" {
		t.Fatalf("ResolveUserID() = %q, %v", userID, err)
	}
	if _, err := service.ResolveUserID(context.Background(), "invalid-token"); err == nil {
		t.Fatal("ResolveUserID() accepted an invalid token")
	}
}
