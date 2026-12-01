package gemini

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"ai-chat-box/internal/domain/llm"
	usagedomain "ai-chat-box/internal/domain/usage"
)

const maxGeminiResponseBytes = 1 << 20
const maxGeminiErrorBytes = 4 << 10

var _ llm.Responder = (*GeminiClient)(nil)
var _ llm.Streamer = (*GeminiClient)(nil)

func (client *GeminiClient) Respond(ctx context.Context, prompt llm.Prompt) (llm.Response, error) {
	request, err := client.newRequest(ctx, client.endpoint, prompt)
	if err != nil {
		return llm.Response{}, err
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		return llm.Response{}, fmt.Errorf("send Gemini request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return llm.Response{}, readGeminiHTTPError(response)
	}

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiResponseBytes+1))
	if err != nil {
		return llm.Response{}, fmt.Errorf("read Gemini response: %w", err)
	}
	if len(responseBody) > maxGeminiResponseBytes {
		return llm.Response{}, errors.New("Gemini response exceeded the size limit")
	}

	var result geminiResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return llm.Response{}, fmt.Errorf("decode Gemini response: %w", err)
	}

	reply := generatedText(result)
	if strings.TrimSpace(reply) == "" {
		return llm.Response{}, errors.New("Gemini returned no generated text")
	}

	return llm.Response{
		Text: reply,
		Usage: llm.TokenUsage{
			InputTokens:  result.UsageMetadata.PromptTokenCount,
			OutputTokens: result.UsageMetadata.CandidatesTokenCount,
		},
	}, nil
}

func (client *GeminiClient) Stream(
	ctx context.Context,
	prompt llm.Prompt,
	onChunk func(string) error,
) (llm.Response, error) {
	if onChunk == nil {
		return llm.Response{}, errors.New("Gemini stream callback is required")
	}

	streamURL := client.streamURL
	if streamURL == "" {
		streamURL = strings.TrimSuffix(client.endpoint, ":generateContent") + ":streamGenerateContent?alt=sse"
	}
	request, err := client.newRequest(ctx, streamURL, prompt)
	if err != nil {
		return llm.Response{}, err
	}
	request.Header.Set("Accept", "text/event-stream")

	response, err := client.httpClient.Do(request)
	if err != nil {
		return llm.Response{}, fmt.Errorf("send Gemini stream request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return llm.Response{}, readGeminiHTTPError(response)
	}

	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64*1024), maxGeminiResponseBytes)
	var eventData strings.Builder
	var reply strings.Builder
	var outputTokens int64
	var inputTokens int64
	totalBytes := 0

	consumeEvent := func() error {
		data := strings.TrimSpace(eventData.String())
		eventData.Reset()
		if data == "" || data == "[DONE]" {
			return nil
		}

		var result geminiResponse
		if err := json.Unmarshal([]byte(data), &result); err != nil {
			return fmt.Errorf("decode Gemini stream event: %w", err)
		}
		text := generatedText(result)
		if result.UsageMetadata.PromptTokenCount > 0 {
			inputTokens = result.UsageMetadata.PromptTokenCount
		}
		if result.UsageMetadata.CandidatesTokenCount > 0 {
			outputTokens = result.UsageMetadata.CandidatesTokenCount
		}
		if text == "" {
			return nil
		}
		totalBytes += len(text)
		if totalBytes > maxGeminiResponseBytes {
			return errors.New("Gemini response exceeded the size limit")
		}
		reply.WriteString(text)
		if err := onChunk(text); err != nil {
			return fmt.Errorf("deliver Gemini response chunk: %w", err)
		}
		return nil
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return llm.Response{}, err
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := consumeEvent(); err != nil {
				return llm.Response{}, err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if eventData.Len()+len(value) > maxGeminiResponseBytes {
				return llm.Response{}, errors.New("Gemini stream event exceeded the size limit")
			}
			if eventData.Len() > 0 {
				eventData.WriteByte('\n')
			}
			eventData.WriteString(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return llm.Response{}, fmt.Errorf("read Gemini stream: %w", err)
	}
	if err := consumeEvent(); err != nil {
		return llm.Response{}, err
	}
	if strings.TrimSpace(reply.String()) == "" {
		return llm.Response{}, errors.New("Gemini returned no generated text")
	}
	return llm.Response{
		Text: reply.String(),
		Usage: llm.TokenUsage{
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
		},
	}, nil
}

func (client *GeminiClient) newRequest(ctx context.Context, endpoint string, prompt llm.Prompt) (*http.Request, error) {
	payload := requestPayload(prompt)
	payload.GenerationConfig = &geminiGenerationConfig{
		MaxOutputTokens: usagedomain.MaxOutputTokens,
	}
	if os.Getenv("RAG_DEBUG") == "true" {
		requestBody, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode Gemini request: %w", err)
		}
		historyBytes := 0
		for _, message := range prompt.History {
			historyBytes += len(message.Content)
		}
		sourceBytes := 0
		for _, source := range prompt.Sources {
			sourceBytes += len(source.Text)
		}
		fmt.Printf("[RAG DEBUG] Gemini API request: json_payload_bytes=%d prompt_text_bytes=%d system_instruction_bytes=%d history_messages=%d history_text_bytes=%d sources=%d source_text_bytes=%d\n",
			len(requestBody), len(prompt.Text), len(prompt.SystemInstruction), len(prompt.History),
			historyBytes, len(prompt.Sources), sourceBytes)
		fmt.Println("[RAG DEBUG] exact prompt text sent to Gemini:\n" + prompt.Text)
	}

	requestBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Gemini request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return nil, fmt.Errorf("create Gemini request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)
	return request, nil
}

func requestPayload(prompt llm.Prompt) geminiRequest {
	payload := geminiRequest{Contents: promptContents(prompt)}
	if prompt.SystemInstruction != "" {
		payload.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: prompt.SystemInstruction}},
		}
	}
	return payload
}

func promptContents(prompt llm.Prompt) []geminiContent {
	contents := make([]geminiContent, 0, len(prompt.History)+1)
	for _, message := range prompt.History {
		role := "user"
		if message.Role == llm.AssistantRole {
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: message.Content}},
		})
	}
	contents = append(contents, geminiContent{
		Role:  "user",
		Parts: []geminiPart{{Text: prompt.Text}},
	})
	return contents
}

func tokenCountPayload(model string, prompt llm.Prompt) geminiTokenCountRequest {
	payload := geminiTokenCountRequest{
		GenerateContentRequest: &geminiTokenCountGenerateContentRequest{
			Model:    model,
			Contents: promptContents(prompt),
		},
	}
	if prompt.SystemInstruction != "" {
		payload.GenerateContentRequest.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: prompt.SystemInstruction}},
		}
	}
	return payload
}

func (client *GeminiClient) CountPromptTokens(ctx context.Context, prompt llm.Prompt) (int64, error) {
	payload := tokenCountPayload(client.model, prompt)
	return client.countTokens(ctx, client.endpoint, payload)
}

func (client *GeminiClient) CountEmbeddingTokens(ctx context.Context, texts []string) (int64, error) {
	if len(texts) == 0 {
		return 0, nil
	}
	contents := make([]geminiContent, 0, len(texts))
	for _, text := range texts {
		contents = append(contents, geminiContent{Parts: []geminiPart{{Text: text}}})
	}
	return client.countTokens(ctx, client.embeddingEndpoint, geminiTokenCountRequest{Contents: contents})
}

func (client *GeminiClient) CountOutputTokens(ctx context.Context, text string) (int64, error) {
	return client.CountPromptTokens(ctx, llm.Prompt{Text: text})
}

func (client *GeminiClient) countTokens(
	ctx context.Context,
	modelEndpoint string,
	payload geminiTokenCountRequest,
) (int64, error) {
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("encode Gemini token count request: %w", err)
	}
	endpoint := strings.TrimSuffix(modelEndpoint, ":generateContent") + ":countTokens"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return 0, fmt.Errorf("create Gemini token count request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)
	response, err := client.httpClient.Do(request)
	if err != nil {
		return 0, fmt.Errorf("send Gemini token count request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return 0, readGeminiHTTPError(response)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiResponseBytes+1))
	if err != nil {
		return 0, fmt.Errorf("read Gemini token count response: %w", err)
	}
	if len(body) > maxGeminiResponseBytes {
		return 0, errors.New("Gemini token count response exceeded the size limit")
	}
	var result geminiTokenCountResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("decode Gemini token count response: %w", err)
	}
	if result.TotalTokens < 0 {
		return 0, errors.New("Gemini returned an invalid token count")
	}
	return result.TotalTokens, nil
}

func readGeminiHTTPError(response *http.Response) error {
	errorBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiErrorBytes+1))
	if err != nil {
		return fmt.Errorf("read Gemini error response: %w", err)
	}
	if len(errorBody) <= maxGeminiErrorBytes {
		var result geminiErrorResponse
		if err := json.Unmarshal(errorBody, &result); err == nil {
			message := strings.TrimSpace(result.Error.Message)
			if message != "" {
				return fmt.Errorf("Gemini returned HTTP %d: %s", response.StatusCode, message)
			}
		}
	}
	return fmt.Errorf("Gemini returned HTTP %d", response.StatusCode)
}

func generatedText(result geminiResponse) string {
	var reply strings.Builder
	if len(result.Candidates) > 0 {
		for _, part := range result.Candidates[0].Content.Parts {
			reply.WriteString(part.Text)
		}
	}
	return reply.String()
}
