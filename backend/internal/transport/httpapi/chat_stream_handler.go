package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type streamChunk struct {
	Text string `json:"text"`
}

type streamStatus struct {
	Message string `json:"message"`
}

type streamCompletion struct {
	References []ChatReference `json:"references"`
	Documents  []ChatDocument  `json:"documents,omitempty"`
}

type streamFailure struct {
	Error  string `json:"error"`
	Status int    `json:"status"`
}

func (handler *ChatHandler) Stream(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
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
	} else if isDocumentGenerationRequest(request.Message) {
		status = "Generating your document..."
	}
	if err := writeStreamEvent(c, "status", streamStatus{Message: status}); err != nil {
		return
	}

	prompt := promptFromRequest(request)
	prompt.OnStatus = func(message string) error {
		return writeStreamEvent(c, "status", streamStatus{Message: message})
	}
	response, err := handler.service.Stream(
		c.Request.Context(),
		userID,
		prompt,
		uploads,
		func(text string) error {
			return writeStreamEvent(c, "chunk", streamChunk{Text: text})
		},
	)
	if err != nil {
		if c.Request.Context().Err() != nil {
			return
		}
		message, statusCode := "LLM request failed", http.StatusBadGateway
		if status, responseMessage, ok := chatErrorResponse(err); ok {
			message, statusCode = responseMessage, status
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
	documents := make([]ChatDocument, 0, len(response.Documents))
	for _, document := range response.Documents {
		documents = append(documents, ChatDocument{
			ID: document.ID, ConversationID: document.ConversationID,
			Name: document.Name, Format: document.Format,
			URL: "/documents/" + document.ID,
		})
	}
	if err := writeStreamEvent(c, "complete", streamCompletion{References: references, Documents: documents}); err != nil {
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

func isDocumentGenerationRequest(message string) bool {
	message = strings.ToLower(strings.TrimSpace(message))
	if message == "" {
		return false
	}
	for _, keyword := range []string{
		"pdf", "docx", "word document", "markdown document",
		"generate document", "create document", "make document",
		"generate a pdf", "create a pdf", "make a pdf",
	} {
		if strings.Contains(message, keyword) {
			return true
		}
	}
	return strings.Contains(message, "generate") &&
		(strings.Contains(message, "report") || strings.Contains(message, "document"))
}
