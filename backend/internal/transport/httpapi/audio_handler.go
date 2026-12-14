package httpapi

import (
	"context"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	maxAudioUploadBytes  = 25 << 20
	audioMultipartMemory = 4 << 20
)

var supportedAudioExtensions = map[string]struct{}{
	".flac": {},
	".m4a":  {},
	".mp3":  {},
	".mp4":  {},
	".mpeg": {},
	".mpga": {},
	".ogg":  {},
	".wav":  {},
	".webm": {},
}

type audioTranscriber interface {
	Transcribe(context.Context, string, []byte) (string, error)
}

type AudioHandler struct {
	transcriber audioTranscriber
	logger      *slog.Logger
	maxAudio    int64
}

func NewAudioHandler(transcriber audioTranscriber, logger *slog.Logger) *AudioHandler {
	return NewAudioHandlerWithMaxSize(transcriber, logger, maxAudioUploadBytes)
}

func NewAudioHandlerWithMaxSize(transcriber audioTranscriber, logger *slog.Logger, maxAudio int64) *AudioHandler {
	return &AudioHandler{transcriber: transcriber, logger: logger, maxAudio: maxAudio}
}

func (handler *AudioHandler) Transcribe(c *gin.Context) {
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if contentType != "multipart/form-data" {
		writeError(c, http.StatusBadRequest, "request must contain a multipart audio file")
		return
	}

	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		handler.maxAudio+(1<<20),
	)
	parseErr := c.Request.ParseMultipartForm(audioMultipartMemory)
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	if parseErr != nil {
		if isMaxBytesError(parseErr) {
			writeError(c, http.StatusRequestEntityTooLarge, "audio file exceeds the configured size limit")
			return
		}
		writeError(c, http.StatusBadRequest, "invalid audio upload")
		return
	}
	if c.Request.MultipartForm == nil {
		writeError(c, http.StatusBadRequest, "request must contain one audio file")
		return
	}

	if len(c.Request.MultipartForm.File) != 1 {
		writeError(c, http.StatusBadRequest, "request must contain one audio file")
		return
	}
	files := c.Request.MultipartForm.File["file"]
	if len(files) != 1 {
		writeError(c, http.StatusBadRequest, "request must contain one audio file")
		return
	}
	fileHeader := files[0]
	if strings.ContainsAny(fileHeader.Filename, "\r\n") {
		writeError(c, http.StatusBadRequest, "audio filename is invalid")
		return
	}
	extension := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if _, ok := supportedAudioExtensions[extension]; !ok {
		writeError(
			c,
			http.StatusBadRequest,
			"unsupported audio format; use WAV, MP3, M4A, MP4, OGG, WebM, or FLAC",
		)
		return
	}
	if fileHeader.Size == 0 {
		writeError(c, http.StatusBadRequest, "audio file cannot be empty")
		return
	}
	if fileHeader.Size > handler.maxAudio {
		writeError(c, http.StatusRequestEntityTooLarge, "audio file exceeds the configured size limit")
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		writeError(c, http.StatusBadRequest, "could not read audio file")
		return
	}
	audio, readErr := io.ReadAll(io.LimitReader(file, handler.maxAudio+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		writeError(c, http.StatusBadRequest, "could not read audio file")
		return
	}
	if int64(len(audio)) > handler.maxAudio {
		writeError(c, http.StatusRequestEntityTooLarge, "audio file exceeds the configured size limit")
		return
	}

	transcript, err := handler.transcriber.Transcribe(
		c.Request.Context(),
		fileHeader.Filename,
		audio,
	)
	if err != nil {
		if c.Request.Context().Err() != nil {
			return
		}
		handler.logger.Error("transcribe audio with local Whisper", "error", err)
		writeError(c, http.StatusBadGateway, "local transcription service failed")
		return
	}
	transcript = strings.TrimSpace(transcript)
	if transcript == "" {
		writeError(c, http.StatusUnprocessableEntity, "no speech was detected in the audio")
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": transcript})
}
