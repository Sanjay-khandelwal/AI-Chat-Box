package llm

import (
	"context"
	"encoding/json"
)

type Prompt struct {
	SystemInstruction     string
	Text                  string
	Sources               []Source
	History               []Message
	MCPUserID             string
	ImageUserID           string
	MCPWriteConfirmedTool string
	MCPWriteConfirmedArgs json.RawMessage
	EnsureUsageBudget     func(context.Context, int64, int64) error
}

type Response struct {
	Text       string
	References []Reference
	Usage      TokenUsage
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

type ImageGenerator interface {
	Generate(context.Context, string) (GeneratedImage, error)
	Image(string) (GeneratedImage, bool)
}

type ToolProvider interface {
	ListTools(context.Context, string) ([]Tool, error)
	CallTool(context.Context, string, string, json.RawMessage) (ToolResult, error)
}
