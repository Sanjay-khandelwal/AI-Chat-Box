package llm

type Prompt struct {
	SystemInstruction string
	Text              string
	Sources           []Source
	History           []Message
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
