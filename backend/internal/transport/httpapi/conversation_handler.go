package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/application/chat"
	conversationapp "ai-chat-box/internal/application/conversation"
	conversationdomain "ai-chat-box/internal/domain/conversation"
	"ai-chat-box/internal/domain/llm"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

type ConversationHandler struct {
	conversations conversationapp.Service
	chat          chat.Service
	logger        *slog.Logger
}

func NewConversationHandler(
	conversations conversationapp.Service,
	chatService chat.Service,
	logger *slog.Logger,
) *ConversationHandler {
	return &ConversationHandler{
		conversations: conversations,
		chat:          chatService,
		logger:        logger,
	}
}

func (handler *ConversationHandler) List(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	conversations, err := handler.conversations.List(c.Request.Context(), userID)
	if err != nil {
		handler.logger.Error("list conversations", "error", err)
		writeError(c, http.StatusInternalServerError, "could not load conversations")
		return
	}
	response := ConversationListResponse{
		Conversations: make([]ConversationSummaryResponse, 0, len(conversations)),
	}
	for _, conversation := range conversations {
		response.Conversations = append(response.Conversations, summaryResponse(conversation))
	}
	c.JSON(http.StatusOK, response)
}

func (handler *ConversationHandler) Create(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	conversation, err := handler.conversations.Create(c.Request.Context(), userID)
	if err != nil {
		handler.logger.Error("create conversation", "error", err)
		writeError(c, http.StatusInternalServerError, "could not create a conversation")
		return
	}
	c.JSON(http.StatusCreated, conversationResponse(conversation))
}

func (handler *ConversationHandler) Get(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	conversation, err := handler.conversations.Get(c.Request.Context(), userID, c.Param("conversationID"))
	if err != nil {
		handler.writeConversationError(c, "get conversation", err)
		return
	}
	c.JSON(http.StatusOK, conversationResponse(conversation))
}

func (handler *ConversationHandler) Delete(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	if err := handler.conversations.Delete(c.Request.Context(), userID, c.Param("conversationID")); err != nil {
		handler.writeConversationError(c, "delete conversation", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (handler *ConversationHandler) StreamMessage(c *gin.Context) {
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
	response, err := handler.chat.StreamInConversation(
		c.Request.Context(),
		userID,
		c.Param("conversationID"),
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
		message, statusCode := conversationStreamError(err)
		if statusCode == http.StatusBadGateway {
			handler.logger.Error("stream conversation response", "error", err)
		}
		if writeErr := writeStreamEvent(c, "error", streamFailure{Error: message, Status: statusCode}); writeErr != nil {
			handler.logger.Error("write conversation stream error", "error", writeErr)
		}
		return
	}
	documents := make([]ChatDocument, 0, len(response.Documents))
	for _, document := range response.Documents {
		documents = append(documents, ChatDocument{
			ID: document.ID, ConversationID: document.ConversationID,
			Name: document.Name, Format: document.Format,
			URL: "/documents/" + document.ID,
		})
	}
	if err := writeStreamEvent(c, "complete", streamCompletion{
		References: referencesResponse(response.References),
		Documents:  documents,
	}); err != nil {
		handler.logger.Error("write conversation stream completion", "error", err)
	}
}

func (handler *ConversationHandler) writeConversationError(c *gin.Context, operation string, err error) {
	if errors.Is(err, conversationdomain.ErrNotFound) {
		writeError(c, http.StatusNotFound, "conversation not found")
		return
	}
	handler.logger.Error(operation, "error", err)
	writeError(c, http.StatusInternalServerError, "could not complete the conversation request")
}

func conversationStreamError(err error) (string, int) {
	if status, message, ok := chatErrorResponse(err); ok {
		return message, status
	}
	switch {
	case errors.Is(err, conversationdomain.ErrNotFound):
		return "conversation not found", http.StatusNotFound
	case errors.Is(err, conversationdomain.ErrMessageLimit):
		return "this conversation has reached its message limit", http.StatusConflict
	case errors.Is(err, conversationdomain.ErrMessageTooLarge):
		return "conversation message exceeds the supported size", http.StatusRequestEntityTooLarge
	case errors.Is(err, conversationdomain.ErrInvalidMessage):
		return "message cannot be empty", http.StatusBadRequest
	}
	return "LLM request failed", http.StatusBadGateway
}

func summaryResponse(summary conversationdomain.Summary) ConversationSummaryResponse {
	return ConversationSummaryResponse{
		ID:        summary.ID,
		Title:     summary.Title,
		CreatedAt: formatTime(summary.CreatedAt),
		UpdatedAt: formatTime(summary.UpdatedAt),
	}
}

func conversationResponse(conversation conversationdomain.Conversation) ConversationResponse {
	messages := make([]ConversationMessageResponse, 0, len(conversation.Messages))
	for _, message := range conversation.Messages {
		messages = append(messages, ConversationMessageResponse{
			ID:          message.ID,
			Role:        string(message.Role),
			Content:     message.Content,
			Attachments: message.Attachments,
			References:  referencesResponse(message.References),
			Documents:   conversationDocumentsResponse(message.Documents),
			Incomplete:  message.Incomplete,
			CreatedAt:   formatTime(message.CreatedAt),
		})
	}
	return ConversationResponse{
		ID:        conversation.ID,
		Title:     conversation.Title,
		CreatedAt: formatTime(conversation.CreatedAt),
		UpdatedAt: formatTime(conversation.UpdatedAt),
		Messages:  messages,
	}
}

func conversationDocumentsResponse(documents []conversationdomain.Document) []ChatDocument {
	response := make([]ChatDocument, 0, len(documents))
	for _, document := range documents {
		response = append(response, ChatDocument{
			ID: document.ID, ConversationID: document.ConversationID,
			Name: document.Name, Format: document.Format,
			URL: "/documents/" + document.ID,
		})
	}
	return response
}

func referencesResponse(references []llm.Reference) []ChatReference {
	response := make([]ChatReference, 0, len(references))
	for _, reference := range references {
		response = append(response, ChatReference{
			ID:       reference.ID,
			Name:     reference.Name,
			Location: reference.Location,
		})
	}
	return response
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func authenticatedUserID(c *gin.Context) (string, bool) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
	}
	return userID, ok
}
