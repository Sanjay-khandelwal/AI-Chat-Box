package settings

import (
	"context"
	"errors"
	"strings"
	"testing"

	domain "ai-chat-box/internal/domain/settings"
)

type fakeRepository struct {
	configuration domain.Configuration
}

func (repository *fakeRepository) Get(context.Context, string) (domain.Configuration, error) {
	return repository.configuration, nil
}

func (repository *fakeRepository) Set(
	_ context.Context,
	_ string,
	systemPrompt string,
) (domain.Configuration, error) {
	repository.configuration.SystemPrompt = systemPrompt
	return repository.configuration, nil
}

func TestUpdateTrimsAndPersistsSystemPrompt(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	configuration, err := service.Update(context.Background(), "user-1", "  Be concise.  ")
	if err != nil {
		t.Fatalf("Update returned error: %v", err)
	}
	if configuration.SystemPrompt != "Be concise." {
		t.Fatalf("system prompt = %q, want trimmed prompt", configuration.SystemPrompt)
	}
}

func TestUpdateRejectsPromptAboveCharacterLimit(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	_, err := service.Update(
		context.Background(),
		"user-1",
		strings.Repeat("a", domain.MaxSystemPromptCharacters+1),
	)
	if !errors.Is(err, domain.ErrInvalidSystemPrompt) {
		t.Fatalf("Update error = %v, want ErrInvalidSystemPrompt", err)
	}
	if repository.configuration.SystemPrompt != "" {
		t.Fatal("invalid prompt was persisted")
	}
}
