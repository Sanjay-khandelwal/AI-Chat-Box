package gemini

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"ai-chat-box/internal/domain/llm"
)

type GeminiClient struct {
	apiKey               string
	httpClient           *http.Client
	model                string
	endpoint             string
	streamURL            string
	embeddingEndpoint    string
	embeddingModel       string
	toolProvider         llm.ToolProvider
	imageToolProvider    llm.ToolProvider
	documentToolProvider llm.ToolProvider
}

func NewGeminiClient(apiKey, model string, timeout time.Duration, embeddingModels ...string) *GeminiClient {
	modelEndpoint := "https://generativelanguage.googleapis.com/v1beta/models/" + url.PathEscape(model)
	embeddingModel := "gemini-embedding-001"
	if len(embeddingModels) > 0 && embeddingModels[0] != "" {
		embeddingModel = embeddingModels[0]
	}
	embeddingModel = strings.TrimPrefix(embeddingModel, "models/")
	embeddingEndpoint :=
		"https://generativelanguage.googleapis.com/v1beta/models/" +
			url.PathEscape(embeddingModel)
	return &GeminiClient{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
		model:             "models/" + model,
		endpoint:          modelEndpoint + ":generateContent",
		streamURL:         modelEndpoint + ":streamGenerateContent?alt=sse",
		embeddingEndpoint: embeddingEndpoint,
		embeddingModel:    "models/" + embeddingModel,
	}
}

func NewGeminiClientWithToolProvider(
	apiKey string,
	model string,
	timeout time.Duration,
	embeddingModel string,
	toolProvider llm.ToolProvider,
) *GeminiClient {
	client := NewGeminiClient(apiKey, model, timeout, embeddingModel)
	client.toolProvider = toolProvider
	return client
}

func NewGeminiClientWithImageTool(
	apiKey string,
	model string,
	timeout time.Duration,
	embeddingModel string,
	toolProvider llm.ToolProvider,
	imageToolProvider llm.ToolProvider,
) *GeminiClient {
	client := NewGeminiClientWithToolProvider(
		apiKey,
		model,
		timeout,
		embeddingModel,
		toolProvider,
	)
	client.imageToolProvider = imageToolProvider
	return client
}

func NewGeminiClientWithDocumentTool(
	apiKey string,
	model string,
	timeout time.Duration,
	embeddingModel string,
	toolProvider llm.ToolProvider,
	imageToolProvider llm.ToolProvider,
	documentToolProvider llm.ToolProvider,
) *GeminiClient {
	client := NewGeminiClientWithImageTool(
		apiKey,
		model,
		timeout,
		embeddingModel,
		toolProvider,
		imageToolProvider,
	)
	client.documentToolProvider = documentToolProvider
	return client
}
