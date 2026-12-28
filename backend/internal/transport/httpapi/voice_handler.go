package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	applicationvoice "ai-chat-box/internal/application/voice"
	"ai-chat-box/internal/transport/httpapi/middleware"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const (
	maxVoiceSessions      = 8
	voiceHandshakeTimeout = 10 * time.Second
	voiceWriteTimeout     = 15 * time.Second
	voicePingInterval     = 30 * time.Second
	voicePongTimeout      = 90 * time.Second
)

type voiceProcessor interface {
	ProcessAudio(context.Context, string, string, string, string, []byte, applicationvoice.SendEvent) error
}

type voicePreviewSynthesizer interface {
	SynthesizeVoice(context.Context, string, string) ([]byte, error)
}

type VoiceHandler struct {
	processor    voiceProcessor
	synthesizer  voicePreviewSynthesizer
	logger       *slog.Logger
	defaultVoice string
	voices       []applicationvoice.VoiceOption
	maxAudio     int64
	sampleRate   int
	origins      map[string]struct{}
	slots        chan struct{}
}

func NewVoiceHandler(
	processor voiceProcessor,
	logger *slog.Logger,
	maxAudio int64,
	sampleRate int,
	allowedOrigins []string,
	synthesizer voicePreviewSynthesizer,
	defaultVoice string,
) *VoiceHandler {
	origins := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		parsed, err := url.Parse(origin)
		if err == nil && parsed.Host != "" {
			origins[strings.ToLower(parsed.Scheme+"://"+parsed.Host)] = struct{}{}
		}
	}
	return &VoiceHandler{
		processor:    processor,
		synthesizer:  synthesizer,
		logger:       logger,
		defaultVoice: defaultVoice,
		voices:       applicationvoice.AvailableVoices(defaultVoice),
		maxAudio:     maxAudio,
		sampleRate:   sampleRate,
		origins:      origins,
		slots:        make(chan struct{}, maxVoiceSessions),
	}
}

type voiceClientMessage struct {
	Type           string `json:"type"`
	ConversationID string `json:"conversation_id"`
	Filename       string `json:"filename"`
	Voice          string `json:"voice"`
}

type voiceServerMessage struct {
	Type            string          `json:"type"`
	ConversationID  string          `json:"conversation_id,omitempty"`
	Transcript      string          `json:"transcript,omitempty"`
	Text            string          `json:"text,omitempty"`
	Status          string          `json:"status,omitempty"`
	Message         string          `json:"message,omitempty"`
	Error           string          `json:"error,omitempty"`
	MIMEType        string          `json:"mime_type,omitempty"`
	Data            string          `json:"data,omitempty"`
	References      []ChatReference `json:"references,omitempty"`
	AudioSampleRate int             `json:"audio_sample_rate,omitempty"`
	MaxAudioSize    int64           `json:"max_audio_size,omitempty"`
}

type inboundVoiceMessage struct {
	messageType int
	data        []byte
	err         error
}

type audioSegment struct {
	voice    string
	filename string
	data     []byte
}

const voicePreviewText = "Hello! I'm ready to help. What would you like to explore today?"

func (handler *VoiceHandler) Options(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"voices":        handler.voices,
		"default_voice": handler.defaultVoice,
	})
}

func (handler *VoiceHandler) Preview(c *gin.Context) {
	if _, ok := middleware.AuthenticatedUserID(c); !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if handler.synthesizer == nil {
		writeError(c, http.StatusServiceUnavailable, "voice previews are unavailable")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
	var request struct {
		Voice string `json:"voice"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "provide a valid voice selection")
		return
	}
	request.Voice = strings.TrimSpace(request.Voice)
	if !applicationvoice.IsAvailableVoice(handler.voices, request.Voice) {
		writeError(c, http.StatusBadRequest, "the selected voice is not available")
		return
	}
	audio, err := handler.synthesizer.SynthesizeVoice(c.Request.Context(), voicePreviewText, request.Voice)
	if err != nil {
		handler.logger.Error("synthesize voice preview", "error", err)
		writeError(c, http.StatusBadGateway, "could not play this voice preview")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "audio/wav", audio)
}

func (handler *VoiceHandler) Synthesize(c *gin.Context) {
	if _, ok := middleware.AuthenticatedUserID(c); !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if handler.synthesizer == nil {
		writeError(c, http.StatusServiceUnavailable, "voice synthesis is unavailable")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	var request struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "provide valid text and voice selection")
		return
	}
	request.Text = strings.TrimSpace(request.Text)
	request.Voice = strings.TrimSpace(request.Voice)
	if request.Text == "" {
		writeError(c, http.StatusBadRequest, "text cannot be empty")
		return
	}
	if !applicationvoice.IsAvailableVoice(handler.voices, request.Voice) {
		writeError(c, http.StatusBadRequest, "the selected voice is not available")
		return
	}
	audio, err := handler.synthesizer.SynthesizeVoice(c.Request.Context(), request.Text, request.Voice)
	if err != nil {
		handler.logger.Error("synthesize text response", "error", err)
		writeError(c, http.StatusBadGateway, "could not synthesize the response")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "audio/wav", audio)
}

func (handler *VoiceHandler) WebSocket(c *gin.Context) {
	select {
	case handler.slots <- struct{}{}:
		defer func() { <-handler.slots }()
	default:
		writeError(c, http.StatusServiceUnavailable, "voice sessions are busy; try again shortly")
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     handler.checkOrigin,
	}
	connection, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer connection.Close()

	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		_ = connection.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "authentication required"),
			time.Now().Add(voiceWriteTimeout),
		)
		return
	}

	connection.SetReadLimit(handler.maxAudio + 4096)
	_ = connection.SetReadDeadline(time.Now().Add(voiceHandshakeTimeout))
	messageType, data, err := connection.ReadMessage()
	if err != nil {
		return
	}
	var startMessage voiceClientMessage
	if messageType != websocket.TextMessage ||
		json.Unmarshal(data, &startMessage) != nil ||
		startMessage.Type != "session_started" ||
		strings.TrimSpace(startMessage.ConversationID) == "" {
		handler.closeWithPolicyError(connection, "send a valid session_started message")
		return
	}
	conversationID := strings.TrimSpace(startMessage.ConversationID)
	voice := strings.TrimSpace(startMessage.Voice)
	if voice == "" {
		voice = handler.defaultVoice
	}
	if !applicationvoice.IsAvailableVoice(handler.voices, voice) {
		handler.closeWithPolicyError(connection, "select an available assistant voice")
		return
	}
	_ = connection.SetReadDeadline(time.Now().Add(voicePongTimeout))
	connection.SetPongHandler(func(string) error {
		return connection.SetReadDeadline(time.Now().Add(voicePongTimeout))
	})

	var writeMu sync.Mutex
	writeEvent := func(event applicationvoice.Event) error {
		payload := voiceServerMessage{
			Type:            event.Type,
			ConversationID:  event.ConversationID,
			Transcript:      event.Transcript,
			Status:          event.Status,
			AudioSampleRate: event.AudioSampleRate,
			MaxAudioSize:    event.MaxAudioSize,
		}
		if event.Type == "error" {
			payload.Error = event.Text
		} else {
			payload.Text = event.Text
		}
		if event.Type == "audio_response" {
			payload.MIMEType = "audio/wav"
			payload.Data = base64.StdEncoding.EncodeToString(event.Audio)
		}
		if event.Type == "ai_response_complete" {
			payload.References = referencesResponse(event.References)
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = connection.SetWriteDeadline(time.Now().Add(voiceWriteTimeout))
		if err := connection.WriteJSON(payload); err != nil {
			return err
		}
		return nil
	}
	if err := writeEvent(applicationvoice.Event{
		Type:            "session_started",
		ConversationID:  conversationID,
		AudioSampleRate: handler.sampleRate,
		MaxAudioSize:    handler.maxAudio,
	}); err != nil {
		return
	}

	sessionContext, cancelSession := context.WithCancel(c.Request.Context())
	defer cancelSession()
	incoming := make(chan inboundVoiceMessage, 1)
	go func() {
		for {
			incomingType, incomingData, readErr := connection.ReadMessage()
			select {
			case incoming <- inboundVoiceMessage{
				messageType: incomingType,
				data:        incomingData,
				err:         readErr,
			}:
			case <-sessionContext.Done():
				return
			}
			if readErr != nil {
				return
			}
		}
	}()

	completed := make(chan error, 1)
	var cancelProcessing context.CancelFunc
	processingActive := false
	var expectedFilename string
	stopping := false
	pingTicker := time.NewTicker(voicePingInterval)
	defer pingTicker.Stop()
	startProcessing := func(segment audioSegment) {
		processContext, cancel := context.WithCancel(sessionContext)
		cancelProcessing = cancel
		processingActive = true
		go func() {
			err := handler.processor.ProcessAudio(
				processContext,
				userID,
				conversationID,
				segment.voice,
				segment.filename,
				segment.data,
				writeEvent,
			)
			completed <- err
		}()
	}

	for {
		select {
		case <-sessionContext.Done():
			if processingActive {
				cancelProcessing()
			}
			return
		case <-pingTicker.C:
			writeMu.Lock()
			err := connection.WriteControl(
				websocket.PingMessage,
				nil,
				time.Now().Add(voiceWriteTimeout),
			)
			writeMu.Unlock()
			if err != nil {
				if processingActive {
					cancelProcessing()
				}
				return
			}
		case processErr := <-completed:
			processingActive = false
			if cancelProcessing != nil {
				cancelProcessing()
				cancelProcessing = nil
			}
			switch {
			case errors.Is(processErr, context.Canceled):
				_ = writeEvent(applicationvoice.Event{
					Type:   "processing_status",
					Status: "interrupted",
				})
			case errors.Is(processErr, applicationvoice.ErrNoSpeech):
				_ = writeEvent(applicationvoice.Event{
					Type: "error",
					Text: "No speech was detected in that segment.",
				})
			case processErr != nil:
				handler.logger.Error("process voice segment", "error", processErr)
				_ = writeEvent(applicationvoice.Event{
					Type: "error",
					Text: "Voice processing failed. Try again.",
				})
			}
			if stopping {
				_ = writeEvent(applicationvoice.Event{Type: "session_ended"})
				return
			}
		case incomingMessage, open := <-incoming:
			if !open || incomingMessage.err != nil {
				if cancelProcessing != nil {
					cancelProcessing()
				}
				return
			}
			switch incomingMessage.messageType {
			case websocket.TextMessage:
				var command voiceClientMessage
				if err := json.Unmarshal(incomingMessage.data, &command); err != nil {
					handler.closeWithPolicyError(connection, "invalid voice session message")
					return
				}
				switch command.Type {
				case "audio_chunk":
					if stopping || expectedFilename != "" || !validVoiceFilename(command.Filename) {
						handler.closeWithPolicyError(connection, "invalid audio_chunk header")
						return
					}
					if processingActive {
						expectedFilename = command.Filename
						continue
					}
					expectedFilename = command.Filename
				case "interrupt":
					if cancelProcessing != nil {
						cancelProcessing()
					}
				case "session_ended":
					stopping = true
					if !processingActive {
						_ = writeEvent(applicationvoice.Event{Type: "session_ended"})
						return
					}
				default:
					handler.closeWithPolicyError(connection, "unsupported voice session message")
					return
				}
			case websocket.BinaryMessage:
				if expectedFilename == "" {
					handler.closeWithPolicyError(connection, "audio data requires an audio_chunk header")
					return
				}
				if len(incomingMessage.data) == 0 || int64(len(incomingMessage.data)) > handler.maxAudio {
					handler.closeWithPolicyError(connection, "audio segment exceeds the configured size limit")
					return
				}
				segment := audioSegment{
					voice:    voice,
					filename: expectedFilename,
					data:     append([]byte(nil), incomingMessage.data...),
				}
				expectedFilename = ""
				if processingActive {
					continue
				}
				startProcessing(segment)
			default:
				handler.closeWithPolicyError(connection, "unsupported WebSocket frame")
				return
			}
		}
	}
}

func (handler *VoiceHandler) checkOrigin(request *http.Request) bool {
	origin := request.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	_, allowed := handler.origins[strings.ToLower(parsed.Scheme+"://"+parsed.Host)]
	return allowed
}

func (handler *VoiceHandler) closeWithPolicyError(connection *websocket.Conn, message string) {
	_ = connection.WriteControl(
		websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.ClosePolicyViolation, message),
		time.Now().Add(voiceWriteTimeout),
	)
}

func validVoiceFilename(filename string) bool {
	return filename == "speech.wav"
}
