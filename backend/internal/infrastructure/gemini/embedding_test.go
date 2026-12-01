package gemini

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestGeminiEmbed(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(request.URL.Path, ":embedContent") {
			t.Fatalf("unexpected embedding path: %s", request.URL.Path)
		}
		if request.Header.Get("x-goog-api-key") != "test-key" {
			t.Fatalf("unexpected API key header")
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if !strings.Contains(string(body), "RETRIEVAL_DOCUMENT") {
			t.Fatalf("embedding payload missing task type: %s", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(
				`{"embedding":{"values":[0.25,-0.5,1]}}`,
			)),
		}, nil
	})

	values, err := client.Embed(context.Background(), "  document text  ")
	if err != nil {
		t.Fatalf("Embed returned error: %v", err)
	}
	if len(values) != 3 || values[0] != 0.25 || values[1] != -0.5 || values[2] != 1 {
		t.Fatalf("unexpected embedding: %v", values)
	}
}

func TestGeminiEmbedQuery(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if !strings.Contains(string(body), "RETRIEVAL_QUERY") {
			t.Fatalf("query embedding payload missing task type: %s", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(
				`{"embedding":{"values":[1,0]}}`,
			)),
		}, nil
	})

	values, err := client.EmbedQuery(context.Background(), "find authentication")
	if err != nil {
		t.Fatalf("EmbedQuery returned error: %v", err)
	}
	if len(values) != 2 {
		t.Fatalf("unexpected embedding: %v", values)
	}
}

func TestGeminiEmbedBatch(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(request.URL.Path, ":batchEmbedContents") {
			t.Fatalf("unexpected embedding path: %s", request.URL.Path)
		}

		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if !strings.Contains(string(body), `"model":"models/gemini-embedding-001"`) {
			t.Fatalf("batch payload missing model name: %s", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(
				`{"embeddings":[{"values":[1,2]},{"values":[3,4]}]}`,
			)),
		}, nil
	})

	values, err := client.EmbedBatch(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatalf("EmbedBatch returned error: %v", err)
	}
	if len(values) != 2 || len(values[0]) != 2 || len(values[1]) != 2 {
		t.Fatalf("unexpected embeddings: %v", values)
	}
}

func TestGeminiEmbedBatchSplitsLargeRequestsAndPreservesOrder(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	var batchSizes []int
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		var payload geminiBatchEmbeddingRequest
		if err := json.Unmarshal(body, &payload); err != nil {
			t.Fatalf("decode batch request: %v", err)
		}
		if len(payload.Requests) > maxGeminiEmbeddingBatchSize {
			t.Fatalf("batch contained %d requests, maximum is %d",
				len(payload.Requests), maxGeminiEmbeddingBatchSize)
		}
		batchSizes = append(batchSizes, len(payload.Requests))

		embeddings := make([]map[string][]int, len(payload.Requests))
		for index, embeddingRequest := range payload.Requests {
			text := embeddingRequest.Content.Parts[0].Text
			textIndex, err := strconv.Atoi(strings.TrimPrefix(text, "text-"))
			if err != nil {
				t.Fatalf("parse input text %q: %v", text, err)
			}
			embeddings[index] = map[string][]int{"values": {textIndex}}
		}
		responseBody, err := json.Marshal(map[string]any{"embeddings": embeddings})
		if err != nil {
			t.Fatalf("encode batch response: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(string(responseBody))),
		}, nil
	})

	texts := make([]string, 201)
	for index := range texts {
		texts[index] = "text-" + strconv.Itoa(index)
	}
	embeddings, err := client.EmbedBatch(context.Background(), texts)
	if err != nil {
		t.Fatalf("EmbedBatch returned error: %v", err)
	}

	expectedBatchSizes := []int{100, 100, 1}
	if len(batchSizes) != len(expectedBatchSizes) {
		t.Fatalf("made %d batch requests, want %d", len(batchSizes), len(expectedBatchSizes))
	}
	for index, expected := range expectedBatchSizes {
		if batchSizes[index] != expected {
			t.Errorf("batch %d has %d requests, want %d", index+1, batchSizes[index], expected)
		}
	}
	if len(embeddings) != len(texts) {
		t.Fatalf("returned %d embeddings, want %d", len(embeddings), len(texts))
	}
	for index, embedding := range embeddings {
		if len(embedding) != 1 || embedding[0] != float32(index) {
			t.Errorf("embedding %d = %v, want [%d]", index, embedding, index)
		}
	}
}

func TestGeminiCountEmbeddingTokens(t *testing.T) {
	client := NewGeminiClient("test-key", "test-model", time.Second)
	client.httpClient.Transport = roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(request.URL.Path, ":countTokens") ||
			!strings.Contains(request.URL.Path, "gemini-embedding-001") {
			t.Fatalf("unexpected token count path: %s", request.URL.Path)
		}
		if request.Header.Get("x-goog-api-key") != "test-key" {
			t.Fatal("token count request did not include the API key")
		}
		body, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if !strings.Contains(string(body), "first") || !strings.Contains(string(body), "second") {
			t.Fatalf("token count request omitted embedding input: %s", body)
		}
		if strings.Contains(string(body), "generateContentRequest") ||
			strings.Contains(string(body), "generationConfig") {
			t.Fatalf("embedding token count must use top-level contents only: %s", body)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(`{"totalTokens":5}`)),
		}, nil
	})

	count, err := client.CountEmbeddingTokens(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatalf("CountEmbeddingTokens returned error: %v", err)
	}
	if count != 5 {
		t.Fatalf("CountEmbeddingTokens = %d, want 5", count)
	}
}
