package conversation

import (
	"context"
	"fmt"
	"strings"
	"time"

	domain "ai-chat-box/internal/domain/conversation"
)

const maxMessageBytes = 1 << 20

type Service interface {
	List(context.Context, string) ([]domain.Summary, error)
	Create(context.Context, string) (domain.Conversation, error)
	Get(context.Context, string, string) (domain.Conversation, error)
	AddMessage(context.Context, string, string, domain.Message) error
	Delete(context.Context, string, string) error
}

type service struct {
	repository domain.Repository
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository) Service {
	return &service{repository: repository}
}

func (service *service) List(ctx context.Context, userID string) ([]domain.Summary, error) {
	if userID == "" {
		return nil, domain.ErrInvalidOwner
	}
	return service.repository.List(ctx, userID)
}

func (service *service) Create(ctx context.Context, userID string) (domain.Conversation, error) {
	if userID == "" {
		return domain.Conversation{}, domain.ErrInvalidOwner
	}
	now := time.Now().UTC()
	conversation := domain.Conversation{
		UserID:    userID,
		Title:     "New chat",
		CreatedAt: now,
		UpdatedAt: now,
	}
	conversation, err := service.repository.Create(ctx, conversation)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("store conversation: %w", err)
	}
	return conversation, nil
}

func (service *service) Get(ctx context.Context, userID, id string) (domain.Conversation, error) {
	if userID == "" {
		return domain.Conversation{}, domain.ErrInvalidOwner
	}
	conversation, err := service.repository.Get(ctx, userID, id)
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("get conversation: %w", err)
	}
	return conversation, nil
}

func (service *service) AddMessage(ctx context.Context, userID, id string, message domain.Message) error {
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	if message.Role != domain.UserRole && message.Role != domain.AssistantRole {
		return domain.ErrInvalidMessage
	}
	if strings.TrimSpace(message.Content) == "" {
		return domain.ErrInvalidMessage
	}
	if len(message.Content) > maxMessageBytes {
		return domain.ErrMessageTooLarge
	}
	message.CreatedAt = time.Now().UTC()
	if err := service.repository.AppendMessage(ctx, userID, id, message); err != nil {
		return fmt.Errorf("store conversation message: %w", err)
	}
	return nil
}

func (service *service) Delete(ctx context.Context, userID, id string) error {
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	if err := service.repository.Delete(ctx, userID, id); err != nil {
		return fmt.Errorf("delete conversation: %w", err)
	}
	return nil
}
