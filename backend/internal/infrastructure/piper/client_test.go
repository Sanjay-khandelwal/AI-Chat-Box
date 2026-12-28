package piper

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSynthesizeUsesDocumentedHTTPRequestAndReturnsWAV(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/synthesize" {
			t.Errorf("request = %s %s, want POST /synthesize", request.Method, request.URL.Path)
		}
		if request.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", request.Header.Get("Content-Type"))
		}
		var payload struct {
			Text  string `json:"text"`
			Voice string `json:"voice"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode JSON request: %v", err)
		}
		if payload.Text != "Hello from Piper." || payload.Voice != "en_US-amy-medium" {
			t.Errorf("request payload = %+v, want requested text and voice", payload)
		}
		writer.Header().Set("Content-Type", "audio/wav")
		_, _ = writer.Write([]byte("wav data"))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "en_US-lessac-medium", 0, "en_US-amy-medium")
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	audio, err := client.SynthesizeVoice(context.Background(), "Hello from Piper.", "en_US-amy-medium")
	if err != nil {
		t.Fatalf("Synthesize() error = %v", err)
	}
	if string(audio) != "wav data" {
		t.Errorf("audio = %q, want WAV response", audio)
	}
}

func TestCleanSpeechTextRemovesMarkdownAndSymbols(t *testing.T) {
	input := "## **Hello**, [details](https://example.com)\n- First item\n```go\nfmt.Println(\"secret\")\n```"
	got := cleanSpeechText(input)
	want := "Hello, details First item"
	if got != want {
		t.Fatalf("cleanSpeechText() = %q, want %q", got, want)
	}
}

func TestSynthesizeVoiceRejectsUnconfiguredVoice(t *testing.T) {
	client, err := NewClient("http://127.0.0.1:5111", "en_US-lessac-medium", 0)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.SynthesizeVoice(context.Background(), "hello", "en_US-amy-medium"); err == nil {
		t.Fatal("SynthesizeVoice() accepted an unconfigured voice")
	}
}

func TestSynthesizeRejectsNonWAVResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"error":"unavailable"}`))
	}))
	defer server.Close()

	client, err := NewClient(server.URL, "en_US-lessac-medium", 0)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if _, err := client.Synthesize(context.Background(), "hello"); err == nil {
		t.Fatal("Synthesize() accepted a non-WAV response")
	}
}
