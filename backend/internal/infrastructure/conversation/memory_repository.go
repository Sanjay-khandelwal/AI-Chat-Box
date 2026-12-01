package conversation

import (
	"context"
	"sort"
	"sync"

	domain "ai-chat-box/internal/domain/conversation"
)

const maxConversations = 30

type MemoryRepository struct {
	mu            sync.RWMutex
	conversations []domain.Conversation
}

var _ domain.Repository = (*MemoryRepository)(nil)

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{}
}

func (repository *MemoryRepository) List(ctx context.Context, userID string) ([]domain.Summary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if userID == "" {
		return nil, domain.ErrInvalidOwner
	}
	repository.mu.RLock()
	defer repository.mu.RUnlock()

	summaries := make([]domain.Summary, 0, len(repository.conversations))
	for _, conversation := range repository.conversations {
		if conversation.UserID != userID {
			continue
		}
		summaries = append(summaries, domain.Summary{
			ID:        conversation.ID,
			Title:     conversation.Title,
			CreatedAt: conversation.CreatedAt,
			UpdatedAt: conversation.UpdatedAt,
		})
	}
	sort.Slice(summaries, func(left, right int) bool {
		return summaries[left].UpdatedAt.After(summaries[right].UpdatedAt)
	})
	return summaries, nil
}

func (repository *MemoryRepository) Create(ctx context.Context, conversation domain.Conversation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if conversation.UserID == "" {
		return domain.ErrInvalidOwner
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for _, existing := range repository.conversations {
		if existing.ID == conversation.ID {
			return domain.ErrAlreadyExists
		}
	}
	repository.conversations = append(repository.conversations, cloneConversation(conversation))
	repository.trimConversations(conversation.UserID)
	return nil
}

func (repository *MemoryRepository) Get(ctx context.Context, userID, id string) (domain.Conversation, error) {
	if err := ctx.Err(); err != nil {
		return domain.Conversation{}, err
	}
	if userID == "" {
		return domain.Conversation{}, domain.ErrInvalidOwner
	}
	repository.mu.RLock()
	defer repository.mu.RUnlock()

	for _, conversation := range repository.conversations {
		if conversation.ID == id && conversation.UserID == userID {
			return cloneConversation(conversation), nil
		}
	}
	return domain.Conversation{}, domain.ErrNotFound
}

func (repository *MemoryRepository) AppendMessage(
	ctx context.Context,
	userID, id string,
	message domain.Message,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for index := range repository.conversations {
		if repository.conversations[index].ID != id || repository.conversations[index].UserID != userID {
			continue
		}
		if len(repository.conversations[index].Messages) >= domain.MaxMessages {
			return domain.ErrMessageLimit
		}
		repository.conversations[index].AppendMessage(cloneMessage(message))
		return nil
	}
	return domain.ErrNotFound
}

func (repository *MemoryRepository) Delete(ctx context.Context, userID, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if userID == "" {
		return domain.ErrInvalidOwner
	}
	repository.mu.Lock()
	defer repository.mu.Unlock()

	for index, conversation := range repository.conversations {
		if conversation.ID == id && conversation.UserID == userID {
			repository.conversations = append(repository.conversations[:index], repository.conversations[index+1:]...)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (repository *MemoryRepository) trimConversations(userID string) {
	userConversations := make([]domain.Conversation, 0)
	for _, conversation := range repository.conversations {
		if conversation.UserID == userID {
			userConversations = append(userConversations, conversation)
		}
	}
	if len(userConversations) <= maxConversations {
		return
	}
	sort.Slice(userConversations, func(left, right int) bool {
		return userConversations[left].UpdatedAt.After(userConversations[right].UpdatedAt)
	})
	kept := make(map[string]struct{}, maxConversations)
	for _, conversation := range userConversations[:maxConversations] {
		kept[conversation.ID] = struct{}{}
	}
	filtered := repository.conversations[:0]
	for _, conversation := range repository.conversations {
		if conversation.UserID != userID {
			filtered = append(filtered, conversation)
			continue
		}
		if _, ok := kept[conversation.ID]; ok {
			filtered = append(filtered, conversation)
		}
	}
	repository.conversations = filtered
}

func cloneConversation(conversation domain.Conversation) domain.Conversation {
	copy := conversation
	copy.Messages = make([]domain.Message, len(conversation.Messages))
	for index, message := range conversation.Messages {
		copy.Messages[index] = cloneMessage(message)
	}
	return copy
}

func cloneMessage(message domain.Message) domain.Message {
	copy := message
	copy.Attachments = append([]string(nil), message.Attachments...)
	copy.References = append(copy.References[:0:0], message.References...)
	return copy
}
