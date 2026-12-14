package whispercpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientTranscribesWithWhisperServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/inference" {
			t.Errorf("request = %s %s, want POST /inference", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "" {
			t.Error("local Whisper request unexpectedly set Authorization")
		}
		mediaType, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			t.Fatalf("Content-Type = %q, want multipart/form-data", request.Header.Get("Content-Type"))
		}
		form, err := multipart.NewReader(request.Body, params["boundary"]).ReadForm(1 << 20)
		if err != nil {
			t.Fatalf("read multipart request: %v", err)
		}
		defer form.RemoveAll()
		if got := form.Value["response_format"]; len(got) != 1 || got[0] != "json" {
			t.Errorf("response_format = %v, want json", got)
		}
		files := form.File["file"]
		if len(files) != 1 || files[0].Filename != "recording.webm" {
			t.Fatalf("file parts = %+v, want recording.webm", files)
		}
		audioFile, err := files[0].Open()
		if err != nil {
			t.Fatalf("open uploaded audio: %v", err)
		}
		defer audioFile.Close()
		audio, err := io.ReadAll(audioFile)
		if err != nil || string(audio) != "test audio" {
			t.Errorf("uploaded audio = %q, error = %v", audio, err)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(writer, `{"text":"recognized words"}`)
	}))
	defer server.Close()

	client, err := NewClient(server.URL+"/", time.Second)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	client.httpClient = server.Client()

	transcript, err := client.Transcribe(context.Background(), "recording.webm", []byte("test audio"))
	if err != nil {
		t.Fatalf("Transcribe() error = %v", err)
	}
	if transcript != "recognized words" {
		t.Errorf("Transcribe() = %q, want recognized words", transcript)
	}
}

func TestClientRejectsInvalidConfigurationAndAudio(t *testing.T) {
	if _, err := NewClient("file:///tmp/whisper", time.Second); err == nil {
		t.Fatal("NewClient() accepted a non-HTTP URL")
	}
	client, err := NewClient("http://127.0.0.1:8081", time.Second)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	tests := []struct {
		name     string
		filename string
		audio    []byte
		want     string
	}{
		{name: "missing filename", audio: []byte("audio"), want: "filename"},
		{name: "empty audio", filename: "recording.wav", want: "cannot be empty"},
		{name: "invalid filename header", filename: "bad\r\nname.wav", audio: []byte("audio"), want: "invalid"},
		{name: "oversized audio", filename: "recording.wav", audio: make([]byte, maxAudioBytes+1), want: "exceeds"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := client.Transcribe(context.Background(), test.filename, test.audio)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Transcribe() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestClientHonorsContextCancellation(t *testing.T) {
	client, err := NewClient("http://127.0.0.1:8081", time.Second)
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = client.Transcribe(ctx, "recording.wav", []byte("audio"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Transcribe() error = %v, want context canceled", err)
	}
}
