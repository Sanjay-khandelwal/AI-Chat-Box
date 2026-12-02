package settings

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	domain "ai-chat-box/internal/domain/settings"
)

type Service interface {
	Get(context.Context, string) (domain.Configuration, error)
	Update(context.Context, string, string) (domain.Configuration, error)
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
		return domain.Configuration{}, fmt.Errorf("load system prompt: %w", err)
	}
	return configuration, nil
}

func (service *service) Update(ctx context.Context, userID, systemPrompt string) (domain.Configuration, error) {
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	systemPrompt = strings.TrimSpace(systemPrompt)
	if utf8.RuneCountInString(systemPrompt) > domain.MaxSystemPromptCharacters {
		return domain.Configuration{}, domain.ErrInvalidSystemPrompt
	}
	configuration, err := service.repository.Set(ctx, userID, systemPrompt)
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return domain.Configuration{}, err
		}
		return domain.Configuration{}, fmt.Errorf("update system prompt: %w", err)
	}
	return configuration, nil
}
