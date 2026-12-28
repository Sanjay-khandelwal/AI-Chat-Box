package gemini

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"ai-chat-box/internal/domain/llm"
)

const (
	maxGeminiEmbeddingBytes     = 16 << 20
	maxGeminiEmbeddingBatchSize = 100
)

type geminiEmbeddingRequest struct {
	Model                string        `json:"model,omitempty"`
	Content              geminiContent `json:"content"`
	TaskType             string        `json:"taskType,omitempty"`
	OutputDimensionality int           `json:"outputDimensionality,omitempty"`
}

type geminiBatchEmbeddingRequest struct {
	Requests []geminiEmbeddingRequest `json:"requests"`
}

type geminiEmbeddingResponse struct {
	Embedding struct {
		Values []float32 `json:"values"`
	} `json:"embedding"`
}

type geminiBatchEmbeddingResponse struct {
	Embeddings []struct {
		Values []float32 `json:"values"`
	} `json:"embeddings"`
}

var _ llm.Embedder = (*GeminiClient)(nil)

func (client *GeminiClient) Embed(ctx context.Context, text string) ([]float32, error) {
	return client.embed(ctx, text, "RETRIEVAL_DOCUMENT")
}

func (client *GeminiClient) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	return client.embed(ctx, text, "RETRIEVAL_QUERY")
}

func (client *GeminiClient) embed(ctx context.Context, text, taskType string) ([]float32, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("embedding text cannot be empty")
	}

	requestBody, err := json.Marshal(geminiEmbeddingRequest{
		Model: client.embeddingModel,
		Content: geminiContent{
			Parts: []geminiPart{{Text: text}},
		},
		TaskType:             taskType,
		OutputDimensionality: 768,
	})
	if err != nil {
		return nil, fmt.Errorf("encode Gemini embedding request: %w", err)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		client.embeddingEndpoint+":embedContent",
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return nil, fmt.Errorf("create Gemini embedding request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)

	response, err := client.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Gemini embedding request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, readGeminiHTTPError(response)
	}

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiEmbeddingBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Gemini embedding response: %w", err)
	}
	if len(responseBody) > maxGeminiEmbeddingBytes {
		return nil, errors.New("Gemini embedding response exceeded the size limit")
	}

	var result geminiEmbeddingResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode Gemini embedding response: %w", err)
	}
	if len(result.Embedding.Values) == 0 {
		return nil, errors.New("Gemini returned no embedding values")
	}
	return result.Embedding.Values, nil
}

func (client *GeminiClient) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, errors.New("embedding texts cannot be empty")
	}
	requests := make([]geminiEmbeddingRequest, 0, len(texts))
	for _, text := range texts {
		text = strings.TrimSpace(text)
		if text == "" {
			return nil, errors.New("embedding text cannot be empty")
		}
		requests = append(requests, geminiEmbeddingRequest{
			Model: client.embeddingModel,
			Content: geminiContent{
				Parts: []geminiPart{{Text: text}},
			},
			TaskType:             "RETRIEVAL_DOCUMENT",
			OutputDimensionality: 768,
		})
	}

	embeddings := make([][]float32, 0, len(requests))
	for start := 0; start < len(requests); start += maxGeminiEmbeddingBatchSize {
		end := start + maxGeminiEmbeddingBatchSize
		if end > len(requests) {
			end = len(requests)
		}
		batchEmbeddings, err := client.embedBatch(ctx, requests[start:end])
		if err != nil {
			return nil, fmt.Errorf("embed batch %d: %w", start/maxGeminiEmbeddingBatchSize+1, err)
		}
		embeddings = append(embeddings, batchEmbeddings...)
	}
	return embeddings, nil
}

func (client *GeminiClient) embedBatch(
	ctx context.Context,
	requests []geminiEmbeddingRequest,
) ([][]float32, error) {
	requestBody, err := json.Marshal(geminiBatchEmbeddingRequest{Requests: requests})
	if err != nil {
		return nil, fmt.Errorf("encode Gemini batch embedding request: %w", err)
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		client.embeddingEndpoint+":batchEmbedContents",
		bytes.NewReader(requestBody),
	)
	if err != nil {
		return nil, fmt.Errorf("create Gemini batch embedding request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)

	response, err := client.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Gemini batch embedding request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, readGeminiHTTPError(response)
	}

	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiEmbeddingBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Gemini batch embedding response: %w", err)
	}
	if len(responseBody) > maxGeminiEmbeddingBytes {
		return nil, errors.New("Gemini batch embedding response exceeded the size limit")
	}

	var result geminiBatchEmbeddingResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode Gemini batch embedding response: %w", err)
	}
	if len(result.Embeddings) != len(requests) {
		return nil, fmt.Errorf(
			"Gemini returned %d embeddings for %d texts",
			len(result.Embeddings),
			len(requests),
		)
	}

	embeddings := make([][]float32, len(result.Embeddings))
	for index, embedding := range result.Embeddings {
		if len(embedding.Values) == 0 {
			return nil, fmt.Errorf("Gemini returned no embedding values at index %d", index)
		}
		embeddings[index] = embedding.Values
	}
	return embeddings, nil
}
