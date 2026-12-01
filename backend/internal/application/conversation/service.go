package conversation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	id, err := newID()
	if err != nil {
		return domain.Conversation{}, fmt.Errorf("create conversation ID: %w", err)
	}
	now := time.Now().UTC()
	conversation := domain.Conversation{
		ID:        id,
		UserID:    userID,
		Title:     "New chat",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := service.repository.Create(ctx, conversation); err != nil {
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
	messageID, err := newID()
	if err != nil {
		return fmt.Errorf("create message ID: %w", err)
	}
	message.ID = messageID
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
