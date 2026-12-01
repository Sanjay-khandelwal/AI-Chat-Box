package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/application/chat"
)

type streamChunk struct {
	Text string `json:"text"`
}

type streamStatus struct {
	Message string `json:"message"`
}

type streamCompletion struct {
	References []ChatReference `json:"references"`
}

type streamFailure struct {
	Error  string `json:"error"`
	Status int    `json:"status"`
}

func (handler *ChatHandler) Stream(c *gin.Context) {
	request, uploads, err := bindChatRequest(c)
	if err != nil {
		var requestErr *requestError
		if errors.As(err, &requestErr) {
			writeError(c, requestErr.status, requestErr.message)
			return
		}
		writeError(c, http.StatusBadRequest, "request must contain a message")
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	status := "Generating your response..."
	if len(uploads) > 0 {
		status = "Reading your documents and preparing context..."
	}
	if err := writeStreamEvent(c, "status", streamStatus{Message: status}); err != nil {
		return
	}

	response, err := handler.service.Stream(
		c.Request.Context(),
		promptFromRequest(request),
		uploads,
		func(text string) error {
			return writeStreamEvent(c, "chunk", streamChunk{Text: text})
		},
	)
	if err != nil {
		if c.Request.Context().Err() != nil {
			return
		}
		message := "LLM request failed"
		statusCode := http.StatusBadGateway
		if errors.Is(err, chat.ErrEmptyMessage) {
			message = "message cannot be empty"
			statusCode = http.StatusBadRequest
		} else if documentStatus, documentMessage, ok := documentErrorResponse(err); ok {
			message = documentMessage
			statusCode = documentStatus
		} else {
			handler.logger.Error("stream chat response", "error", err)
		}
		if writeErr := writeStreamEvent(c, "error", streamFailure{Error: message, Status: statusCode}); writeErr != nil {
			handler.logger.Error("write chat stream error", "error", writeErr)
		}
		return
	}

	references := make([]ChatReference, 0, len(response.References))
	for _, reference := range response.References {
		references = append(references, ChatReference{
			ID:       reference.ID,
			Name:     reference.Name,
			Location: reference.Location,
		})
	}
	if err := writeStreamEvent(c, "complete", streamCompletion{References: references}); err != nil {
		handler.logger.Error("write chat stream completion", "error", err)
	}
}

func writeStreamEvent(c *gin.Context, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode chat stream event: %w", err)
	}
	if _, err := fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return fmt.Errorf("write chat stream event: %w", err)
	}
	c.Writer.Flush()
	return nil
}
