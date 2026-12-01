package gemini

import (
	"net/http"
	"net/url"
	"strings"
	"time"
)

type GeminiClient struct {
	apiKey            string
	httpClient        *http.Client
	model             string
	endpoint          string
	streamURL         string
	embeddingEndpoint string
	embeddingModel    string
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
