package gemini

import (
	"context"
	"io"
	"net/http"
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
