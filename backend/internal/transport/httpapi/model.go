package httpapi

type ChatRequest struct {
	Message string `json:"message"`
}

type ChatResponse struct {
	Reply      string          `json:"reply"`
	References []ChatReference `json:"references"`
}

type ChatDocument struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	Name           string `json:"name"`
	Format         string `json:"format"`
	URL            string `json:"url"`
}

type ChatReference struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Location string `json:"location"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type ConversationSummaryResponse struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

type ConversationMessageResponse struct {
	ID          string          `json:"id"`
	Role        string          `json:"role"`
	Content     string          `json:"content"`
	Attachments []string        `json:"attachments,omitempty"`
	References  []ChatReference `json:"references,omitempty"`
	Documents   []ChatDocument  `json:"documents,omitempty"`
	Incomplete  bool            `json:"incomplete,omitempty"`
	CreatedAt   string          `json:"createdAt"`
}

type ConversationResponse struct {
	ID        string                        `json:"id"`
	Title     string                        `json:"title"`
	CreatedAt string                        `json:"createdAt"`
	UpdatedAt string                        `json:"updatedAt"`
	Messages  []ConversationMessageResponse `json:"messages"`
}

type ConversationListResponse struct {
	Conversations []ConversationSummaryResponse `json:"conversations"`
}

type UsageSummaryResponse struct {
	PeriodStart  string               `json:"periodStart"`
	Allowance    float64              `json:"allowance"`
	Used         float64              `json:"used"`
	Reserved     float64              `json:"reserved"`
	Remaining    float64              `json:"remaining"`
	InputTokens  int64                `json:"inputTokens"`
	OutputTokens int64                `json:"outputTokens"`
	Entries      []UsageEntryResponse `json:"entries"`
}

type UsageEntryResponse struct {
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	Credits      float64 `json:"credits"`
	Model        string  `json:"model"`
	CreatedAt    string  `json:"createdAt"`
}

type SystemPromptSettingsResponse struct {
	SystemPrompt    string `json:"systemPrompt"`
	UsesBasePrompt  bool   `json:"usesBasePrompt"`
	MaxPromptLength int    `json:"maxPromptLength"`
}

type UpdateSystemPromptRequest struct {
	SystemPrompt *string `json:"systemPrompt"`
}
