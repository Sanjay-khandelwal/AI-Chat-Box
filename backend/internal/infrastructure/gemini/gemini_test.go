package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai-chat-box/internal/domain/llm"
)

func TestGeminiClientRespond(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %q, want POST", r.Method)
		}
		if r.Header.Get("x-goog-api-key") != "test-api-key" {
			t.Errorf("API key header was not set")
		}

		var request geminiRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if got := request.Contents[0].Parts[0].Text; got != "hello" {
			t.Errorf("prompt = %q, want hello", got)
		}
		if request.SystemInstruction == nil ||
			request.SystemInstruction.Parts[0].Text != "Be concise." {
			t.Errorf("system instruction = %#v, want %q", request.SystemInstruction, "Be concise.")
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"Hi"},{"text":" there"}]}}]}`))
	}))
	defer server.Close()

	client := &GeminiClient{
		apiKey:     "test-api-key",
		httpClient: server.Client(),
		endpoint:   server.URL,
	}

	reply, err := client.Respond(context.Background(), llm.Prompt{
		SystemInstruction: "Be concise.",
		Text:              "hello",
	})
	if err != nil {
		t.Fatalf("Respond() error = %v", err)
	}
	if reply.Text != "Hi there" {
		t.Errorf("Respond() = %q, want %q", reply.Text, "Hi there")
	}
}

func TestGeminiClientRespondRejectsUpstreamError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"model not found"}}`))
	}))
	defer server.Close()

	client := &GeminiClient{
		apiKey:     "test-api-key",
		httpClient: server.Client(),
		endpoint:   server.URL,
	}
	if _, err := client.Respond(context.Background(), llm.Prompt{Text: "hello"}); err == nil {
		t.Fatal("Respond() error = nil, want upstream error")
	} else if !strings.Contains(err.Error(), "model not found") {
		t.Errorf("Respond() error = %q, want upstream detail", err)
	}
}

func TestGeminiClientStreamsTextChunks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Fatal("response writer does not support flushing")
		}
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"A structured\"}]}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\" answer.\"}]}}]}\n\n")
		flusher.Flush()
	}))
	defer server.Close()

	client := &GeminiClient{
		apiKey:     "test-api-key",
		httpClient: server.Client(),
		endpoint:   server.URL + ":generateContent",
		streamURL:  server.URL,
	}
	var chunks []string
	response, err := client.Stream(context.Background(), llm.Prompt{Text: "hello"}, func(chunk string) error {
		chunks = append(chunks, chunk)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	if response.Text != "A structured answer." {
		t.Errorf("Stream() text = %q, want %q", response.Text, "A structured answer.")
	}
	if len(chunks) != 2 || chunks[0] != "A structured" || chunks[1] != " answer." {
		t.Errorf("stream chunks = %#v", chunks)
	}
}
