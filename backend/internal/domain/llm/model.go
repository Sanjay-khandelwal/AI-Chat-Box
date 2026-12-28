package llm

import (
	"context"
	"encoding/json"
	"errors"
)

var ErrGeneratedDocumentNotFound = errors.New("generated document not found")

type Prompt struct {
	SystemInstruction      string
	Text                   string
	Sources                []Source
	History                []Message
	MCPUserID              string
	ImageUserID            string
	MCPWriteConfirmedTool  string
	MCPWriteConfirmedArgs  json.RawMessage
	DocumentUserID         string
	DocumentConversationID string
	OnStatus               func(string) error
	EnsureUsageBudget      func(context.Context, int64, int64) error
}

type Response struct {
	Text       string
	References []Reference
	Usage      TokenUsage
	Documents  []GeneratedDocument
}

type TokenUsage struct {
	InputTokens  int64
	OutputTokens int64
}

type Source struct {
	ID       string
	Name     string
	Location string
	Text     string
}

type Reference struct {
	ID       string
	Name     string
	Location string
}

type Role string

const (
	UserRole      Role = "user"
	AssistantRole Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}

type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

type ToolResult struct {
	Response json.RawMessage
	IsError  bool
}

type GeneratedImage struct {
	ID          string
	ContentType string
	Data        []byte
}

type GeneratedDocument struct {
	ID             string
	ConversationID string
	Name           string
	Format         string
	ContentType    string
	Data           []byte
}

type ImageGenerator interface {
	Generate(context.Context, string) (GeneratedImage, error)
	Image(string) (GeneratedImage, bool)
}

type DocumentGenerator interface {
	Generate(context.Context, string, string, string, string, string) (GeneratedDocument, error)
	Document(context.Context, string, string) (GeneratedDocument, error)
}

type GeneratedDocumentStore interface {
	Save(context.Context, string, string, GeneratedDocument) error
	Get(context.Context, string, string) (GeneratedDocument, error)
}

type ConversationDocumentToolProvider interface {
	CallToolInConversation(context.Context, string, string, string, json.RawMessage) (ToolResult, error)
}

type ToolProvider interface {
	ListTools(context.Context, string) ([]Tool, error)
	CallTool(context.Context, string, string, json.RawMessage) (ToolResult, error)
}
