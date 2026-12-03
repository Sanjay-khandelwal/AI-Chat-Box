package postgresmcp

import (
	"context"
	"errors"
	"testing"

	domain "ai-chat-box/internal/domain/postgresmcp"
	"ai-chat-box/internal/util"
)

type fakeRepository struct {
	configuration domain.Configuration
	ciphertext    []byte
	tokenHash     string
}

func (repository *fakeRepository) Get(context.Context, string) (domain.Configuration, error) {
	return repository.configuration, nil
}

func (repository *fakeRepository) SetConnection(
	_ context.Context,
	_ string,
	ciphertext []byte,
	tokenHash string,
) (bool, error) {
	repository.ciphertext = ciphertext
	if repository.tokenHash == "" {
		repository.tokenHash = tokenHash
		return true, nil
	}
	return false, nil
}

func (repository *fakeRepository) RotateToken(_ context.Context, _ string, tokenHash string) error {
	repository.tokenHash = tokenHash
	return nil
}

func (repository *fakeRepository) Delete(context.Context, string) error {
	repository.ciphertext = nil
	repository.tokenHash = ""
	return nil
}

func (repository *fakeRepository) ResolveConnection(_ context.Context, tokenHash string) ([]byte, error) {
	if tokenHash != repository.tokenHash || len(repository.ciphertext) == 0 {
		return nil, domain.ErrInvalidToken
	}
	return repository.ciphertext, nil
}

func (repository *fakeRepository) ResolveConnectionForUser(_ context.Context, userID string) ([]byte, error) {
	if userID == "" || len(repository.ciphertext) == 0 {
		return nil, domain.ErrConnectionMissing
	}
	return repository.ciphertext, nil
}

type fakeValidator struct {
	err error
}

func (validator fakeValidator) Validate(context.Context, string) error {
	return validator.err
}

func TestSetConnectionEncryptsURLAndReturnsTokenOnlyOnce(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	repository := &fakeRepository{}
	service := NewService(repository, fakeValidator{}, key)
	connectionURL := "postgres://reader:password@db.example.com:5432/app?sslmode=require"

	configuration, token, err := service.SetConnection(context.Background(), "user-id", connectionURL)
	if err != nil {
		t.Fatalf("SetConnection() error = %v", err)
	}
	if !configuration.Connected || !configuration.TokenConfigured {
		t.Fatalf("configuration = %+v, want connected with token", configuration)
	}
	if token == "" {
		t.Fatal("SetConnection() did not return the initial token")
	}
	if string(repository.ciphertext) == connectionURL {
		t.Fatal("connection URL was stored without encryption")
	}
	resolved, err := service.ResolveConnection(context.Background(), token)
	if err != nil {
		t.Fatalf("ResolveConnection() error = %v", err)
	}
	if resolved != connectionURL {
		t.Fatal("resolved connection URL does not match the saved value")
	}

	_, token, err = service.SetConnection(context.Background(), "user-id", connectionURL)
	if err != nil {
		t.Fatalf("second SetConnection() error = %v", err)
	}
	if token != "" {
		t.Fatal("SetConnection() exposed an existing token a second time")
	}
	resolvedForUser, err := service.ResolveConnectionForUser(context.Background(), "user-id")
	if err != nil {
		t.Fatalf("ResolveConnectionForUser() error = %v", err)
	}
	if resolvedForUser != connectionURL {
		t.Fatal("user-based resolution returned an unexpected connection URL")
	}
}

func TestSetConnectionRejectsInvalidURLBeforePersisting(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, fakeValidator{}, []byte("0123456789abcdef0123456789abcdef"))
	_, _, err := service.SetConnection(context.Background(), "user-id", "https://example.com")
	if !errors.Is(err, domain.ErrInvalidConnection) {
		t.Fatalf("SetConnection() error = %v, want ErrInvalidConnection", err)
	}
	if len(repository.ciphertext) != 0 {
		t.Fatal("invalid connection was persisted")
	}
}

func TestSetConnectionReportsValidationFailure(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository, fakeValidator{err: errors.New("connection failed")}, []byte("0123456789abcdef0123456789abcdef"))
	_, _, err := service.SetConnection(
		context.Background(),
		"user-id",
		"postgres://reader:password@db.example.com:5432/app?sslmode=require",
	)
	if !errors.Is(err, domain.ErrConnectionFailed) {
		t.Fatalf("SetConnection() error = %v, want ErrConnectionFailed", err)
	}
	if len(repository.ciphertext) != 0 {
		t.Fatal("connection was persisted after validation failure")
	}
}

func TestRotateAndDeleteRevokePostgresMCPToken(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(
		repository,
		fakeValidator{},
		[]byte("0123456789abcdef0123456789abcdef"),
	)
	connectionURL := "postgres://reader:password@db.example.com:5432/app"
	_, firstToken, err := service.SetConnection(context.Background(), "user-id", connectionURL)
	if err != nil {
		t.Fatalf("SetConnection() error = %v", err)
	}
	secondToken, err := service.RotateToken(context.Background(), "user-id")
	if err != nil {
		t.Fatalf("RotateToken() error = %v", err)
	}
	if firstToken == secondToken {
		t.Fatal("RotateToken() returned the previous token")
	}
	if _, err := service.ResolveConnection(context.Background(), firstToken); !errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("old token resolve error = %v, want ErrInvalidToken", err)
	}
	if resolved, err := service.ResolveConnection(context.Background(), secondToken); err != nil || resolved != connectionURL {
		t.Fatalf("new token resolve = %q, err %v", resolved, err)
	}
	if err := service.Delete(context.Background(), "user-id"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := service.ResolveConnection(context.Background(), secondToken); !errors.Is(err, domain.ErrInvalidToken) {
		t.Fatalf("deleted token resolve error = %v, want ErrInvalidToken", err)
	}
}

func TestEncryptSecretRejectsTamperedCiphertext(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	encrypted, err := util.EncryptSecret(key, []byte("secret"))
	if err != nil {
		t.Fatalf("EncryptSecret() error = %v", err)
	}
	encrypted[len(encrypted)-1] ^= 0xff
	if _, err := util.DecryptSecret(key, encrypted); err == nil {
		t.Fatal("DecryptSecret() accepted tampered ciphertext")
	}
}
