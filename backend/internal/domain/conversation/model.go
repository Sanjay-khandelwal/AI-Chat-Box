package conversation

import (
	"errors"
	"strings"
	"time"

	"ai-chat-box/internal/domain/llm"
)

var (
	ErrNotFound        = errors.New("conversation not found")
	ErrAlreadyExists   = errors.New("conversation already exists")
	ErrInvalidOwner    = errors.New("conversation owner is invalid")
	ErrMessageLimit    = errors.New("conversation message limit reached")
	ErrMessageTooLarge = errors.New("conversation message exceeds the size limit")
	ErrInvalidMessage  = errors.New("conversation message is invalid")
)

const MaxMessages = 100

type Role string

const (
	UserRole      Role = "user"
	AssistantRole Role = "assistant"
)

type Message struct {
	ID          string
	Role        Role
	Content     string
	Attachments []string
	References  []llm.Reference
	Incomplete  bool
	CreatedAt   time.Time
}

type Summary struct {
	ID        string
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Conversation struct {
	ID        string
	UserID    string
	Title     string
	CreatedAt time.Time
	UpdatedAt time.Time
	Messages  []Message
}

func (conversation *Conversation) AppendMessage(message Message) {
	if len(conversation.Messages) == 0 && message.Role == UserRole {
		conversation.Title = titleFromMessage(message.Content)
	}
	conversation.Messages = append(conversation.Messages, message)
	conversation.UpdatedAt = message.CreatedAt
}

func titleFromMessage(message string) string {
	title := strings.Join(strings.Fields(message), " ")
	runes := []rune(title)
	if len(runes) > 42 {
		return string(runes[:42]) + "…"
	}
	return title
}
