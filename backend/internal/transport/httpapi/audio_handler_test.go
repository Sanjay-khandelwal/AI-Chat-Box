package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type mockAudioTranscriber struct {
	transcript string
	err        error
	filename   string
	audio      []byte
}

func (transcriber *mockAudioTranscriber) Transcribe(
	_ context.Context,
	filename string,
	audio []byte,
) (string, error) {
	transcriber.filename = filename
	transcriber.audio = audio
	return transcriber.transcript, transcriber.err
}

func TestAudioHandlerTranscribesUploadedAudio(t *testing.T) {
	gin.SetMode(gin.TestMode)
	transcriber := &mockAudioTranscriber{transcript: "  recognized words  "}
	handler := NewAudioHandler(transcriber, slog.Default())
	router := gin.New()
	router.POST("/audio/transcriptions", handler.Transcribe)

	response := sendAudioUpload(t, router, "recording.webm", []byte("audio data"))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", response.Code, response.Body)
	}
	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if result.Text != "recognized words" {
		t.Errorf("text = %q, want recognized words", result.Text)
	}
	if transcriber.filename != "recording.webm" || string(transcriber.audio) != "audio data" {
		t.Errorf("transcriber received filename %q and audio %q", transcriber.filename, transcriber.audio)
	}
}

func TestAudioHandlerRejectsUnsupportedAudioFormat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAudioHandler(&mockAudioTranscriber{}, slog.Default())
	router := gin.New()
	router.POST("/audio/transcriptions", handler.Transcribe)

	response := sendAudioUpload(t, router, "recording.exe", []byte("not audio"))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", response.Code, response.Body)
	}
}

func TestAudioHandlerEnforcesConfiguredAudioLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAudioHandlerWithMaxSize(&mockAudioTranscriber{}, slog.Default(), 4)
	router := gin.New()
	router.POST("/audio/transcriptions", handler.Transcribe)

	response := sendAudioUpload(t, router, "recording.wav", []byte("12345"))
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413: %s", response.Code, response.Body)
	}
}

func TestAudioHandlerReportsTranscriptionFailuresWithoutLeakingDetails(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewAudioHandler(
		&mockAudioTranscriber{err: errors.New("private upstream detail")},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	router := gin.New()
	router.POST("/audio/transcriptions", handler.Transcribe)

	response := sendAudioUpload(t, router, "recording.wav", []byte("audio data"))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502: %s", response.Code, response.Body)
	}
	if strings.Contains(response.Body.String(), "private upstream detail") {
		t.Fatalf("response leaked internal error: %s", response.Body)
	}
}

func sendAudioUpload(t *testing.T, router http.Handler, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create audio part: %v", err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatalf("write audio part: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/audio/transcriptions", &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
