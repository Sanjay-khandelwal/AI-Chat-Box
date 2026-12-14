package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	applicationvoice "ai-chat-box/internal/application/voice"
	"ai-chat-box/internal/transport/httpapi/middleware"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

type mockVoiceProcessor struct {
	segments chan audioSegment
}

type mockVoicePreviewSynthesizer struct {
	voice string
	text  string
}

func (synthesizer *mockVoicePreviewSynthesizer) SynthesizeVoice(
	_ context.Context,
	text string,
	voice string,
) ([]byte, error) {
	synthesizer.text = text
	synthesizer.voice = voice
	return []byte("wav preview"), nil
}

func (processor *mockVoiceProcessor) ProcessAudio(
	_ context.Context,
	userID string,
	conversationID string,
	voice string,
	filename string,
	audio []byte,
	send applicationvoice.SendEvent,
) error {
	if userID != "user-1" || conversationID != "conversation-1" {
		return errors.New("unexpected session identity")
	}
	processor.segments <- audioSegment{voice: voice, filename: filename, data: audio}
	return send(applicationvoice.Event{
		Type:       "final_transcript",
		Transcript: "recognized speech",
	})
}

func TestVoiceHandlerAcceptsAuthenticatedCompletedSpeechSegment(t *testing.T) {
	gin.SetMode(gin.TestMode)
	processor := &mockVoiceProcessor{segments: make(chan audioSegment, 1)}
	handler := NewVoiceHandler(
		processor,
		nil,
		1024,
		16_000,
		[]string{"http://localhost"},
		&mockVoicePreviewSynthesizer{},
		applicationvoice.DefaultVoiceID,
	)
	router := gin.New()
	router.GET("/voice/ws", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-1")
		handler.WebSocket(c)
	})
	server := httptest.NewServer(router)
	defer server.Close()

	dialer := websocket.Dialer{}
	header := http.Header{"Origin": []string{"http://localhost"}}
	connection, response, err := dialer.Dial(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/voice/ws",
		header,
	)
	if err != nil {
		t.Fatalf("dial WebSocket: %v (response: %v)", err, response)
	}
	defer connection.Close()

	if err := connection.WriteJSON(voiceClientMessage{
		Type:           "session_started",
		ConversationID: "conversation-1",
		Voice:          "en_US-amy-medium",
	}); err != nil {
		t.Fatalf("start session: %v", err)
	}
	var started voiceServerMessage
	if err := connection.ReadJSON(&started); err != nil {
		t.Fatalf("read session_started: %v", err)
	}
	if started.Type != "session_started" ||
		started.ConversationID != "conversation-1" ||
		started.AudioSampleRate != 16_000 ||
		started.MaxAudioSize != 1024 {
		t.Fatalf("session_started = %+v, want conversation/audio configuration", started)
	}

	if err := connection.WriteJSON(voiceClientMessage{
		Type:     "audio_chunk",
		Filename: "speech.wav",
	}); err != nil {
		t.Fatalf("send audio header: %v", err)
	}
	if err := connection.WriteMessage(websocket.BinaryMessage, []byte("wav bytes")); err != nil {
		t.Fatalf("send audio segment: %v", err)
	}
	select {
	case segment := <-processor.segments:
		if segment.filename != "speech.wav" ||
			segment.voice != "en_US-amy-medium" ||
			string(segment.data) != "wav bytes" {
			t.Errorf("segment = %+v, want speech.wav with received bytes", segment)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("voice processor did not receive the completed audio segment")
	}

	var transcript voiceServerMessage
	if err := connection.ReadJSON(&transcript); err != nil {
		t.Fatalf("read transcript: %v", err)
	}
	if transcript.Type != "final_transcript" || transcript.Transcript != "recognized speech" {
		t.Fatalf("transcript = %+v, want final recognized speech", transcript)
	}

	if err := connection.WriteJSON(voiceClientMessage{Type: "session_ended"}); err != nil {
		t.Fatalf("end session: %v", err)
	}
	var ended voiceServerMessage
	if err := connection.ReadJSON(&ended); err != nil {
		t.Fatalf("read session_ended: %v", err)
	}
	if ended.Type != "session_ended" {
		t.Fatalf("session_ended type = %q", ended.Type)
	}
}

func TestVoiceHandlerRejectsUntrustedOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewVoiceHandler(
		&mockVoiceProcessor{segments: make(chan audioSegment, 1)},
		nil,
		1024,
		16_000,
		[]string{"http://localhost"},
		&mockVoicePreviewSynthesizer{},
		applicationvoice.DefaultVoiceID,
	)
	router := gin.New()
	router.GET("/voice/ws", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-1")
		handler.WebSocket(c)
	})
	server := httptest.NewServer(router)
	defer server.Close()

	dialer := websocket.Dialer{}
	header := http.Header{"Origin": []string{"https://untrusted.example"}}
	connection, response, err := dialer.Dial(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/voice/ws",
		header,
	)
	if connection != nil {
		_ = connection.Close()
		t.Fatal("WebSocket connection succeeded for an untrusted origin")
	}
	if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("dial error = %v, response = %v, want HTTP 403", err, response)
	}
}

func TestVoiceHandlerSynthesizesTextResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	synthesizer := &mockVoicePreviewSynthesizer{}
	handler := NewVoiceHandler(
		&mockVoiceProcessor{segments: make(chan audioSegment, 1)},
		nil,
		1024,
		16_000,
		[]string{"http://localhost"},
		synthesizer,
		applicationvoice.DefaultVoiceID,
	)
	router := gin.New()
	router.POST("/voice/synthesize", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-1")
		handler.Synthesize(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/voice/synthesize", strings.NewReader(
		`{"text":"Streaming text becomes audio.","voice":"en_US-amy-medium"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "audio/wav" ||
		response.Body.String() != "wav preview" {
		t.Fatalf("synthesis response = %d, %q, %q", response.Code, response.Header().Get("Content-Type"), response.Body)
	}
	if synthesizer.voice != "en_US-amy-medium" ||
		synthesizer.text != "Streaming text becomes audio." {
		t.Fatalf("synthesis = (%q, %q), want selected voice and text", synthesizer.text, synthesizer.voice)
	}
}

func TestVoiceHandlerPreviewsSelectedVoice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	synthesizer := &mockVoicePreviewSynthesizer{}
	handler := NewVoiceHandler(
		&mockVoiceProcessor{segments: make(chan audioSegment, 1)},
		nil,
		1024,
		16_000,
		[]string{"http://localhost"},
		synthesizer,
		applicationvoice.DefaultVoiceID,
	)
	router := gin.New()
	router.POST("/voice/preview", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-1")
		handler.Preview(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/voice/preview", strings.NewReader(
		`{"voice":"en_US-amy-medium"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK ||
		response.Header().Get("Content-Type") != "audio/wav" ||
		response.Body.String() != "wav preview" {
		t.Fatalf("preview response = %d, %q, %q", response.Code, response.Header().Get("Content-Type"), response.Body)
	}
	if synthesizer.voice != "en_US-amy-medium" || synthesizer.text != voicePreviewText {
		t.Fatalf("preview synthesis = (%q, %q), want selected voice and sample text", synthesizer.voice, synthesizer.text)
	}
}

func TestVoiceHandlerRejectsUnavailablePreviewVoice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	synthesizer := &mockVoicePreviewSynthesizer{}
	handler := NewVoiceHandler(
		&mockVoiceProcessor{segments: make(chan audioSegment, 1)},
		nil,
		1024,
		16_000,
		[]string{"http://localhost"},
		synthesizer,
		applicationvoice.DefaultVoiceID,
	)
	router := gin.New()
	router.POST("/voice/preview", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-1")
		handler.Preview(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/voice/preview", strings.NewReader(
		`{"voice":"../../other-model"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("preview status = %d, want HTTP 400", response.Code)
	}
	if synthesizer.voice != "" {
		t.Fatalf("unavailable voice was synthesized: %q", synthesizer.voice)
	}
}
