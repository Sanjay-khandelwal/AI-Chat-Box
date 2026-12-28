package gemini

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"ai-chat-box/internal/domain/llm"
)

func TestGeminiCountPromptTokensUsesCountTokensFields(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(request.URL.Path, "models/test-model:countTokens") {
			t.Fatalf("unexpected token count path: %s", request.URL.Path)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		var payload struct {
			Contents               []geminiContent `json:"contents"`
			SystemInstruction      json.RawMessage `json:"systemInstruction"`
			GenerationConfig       json.RawMessage `json:"generationConfig"`
			GenerateContentRequest *struct {
				Model             string          `json:"model"`
				SystemInstruction *geminiContent  `json:"systemInstruction"`
				Contents          []geminiContent `json:"contents"`
			} `json:"generateContentRequest"`
		}
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode countTokens payload: %v", err)
		}
		if len(payload.Contents) != 0 ||
			len(payload.SystemInstruction) != 0 ||
			len(payload.GenerationConfig) != 0 ||
			payload.GenerateContentRequest == nil {
			t.Fatalf("unexpected countTokens payload shape: %s", body)
		}
		generateRequest := payload.GenerateContentRequest
		if generateRequest.Model != "models/test-model" ||
			generateRequest.SystemInstruction == nil ||
			len(generateRequest.Contents) != 2 {
			t.Fatalf("unexpected generateContentRequest: %+v", generateRequest)
		}
		for _, expected := range []string{"system prompt", "earlier turn", "current question"} {
			if !strings.Contains(string(body), expected) {
				t.Fatalf("countTokens payload omitted %q: %s", expected, body)
			}
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"totalTokens":12}`)),
		}, nil
	})

	count, err := client.CountPromptTokens(context.Background(), llm.Prompt{
		SystemInstruction: "system prompt",
		History:           []llm.Message{{Role: llm.UserRole, Content: "earlier turn"}},
		Text:              "current question",
	})
	if err != nil {
		t.Fatalf("CountPromptTokens returned error: %v", err)
	}
	if count != 12 {
		t.Fatalf("CountPromptTokens = %d, want 12", count)
	}
}
