package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	appsettings "ai-chat-box/internal/application/settings"
	settingsdomain "ai-chat-box/internal/domain/settings"
)

const maxSystemPromptBodyBytes = 64 << 10

type SettingsHandler struct {
	service appsettings.Service
	logger  *slog.Logger
}

func NewSettingsHandler(service appsettings.Service, logger *slog.Logger) *SettingsHandler {
	return &SettingsHandler{service: service, logger: logger}
}

func (handler *SettingsHandler) GetSystemPrompt(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	configuration, err := handler.service.Get(c.Request.Context(), userID)
	if err != nil {
		handler.writeSystemPromptError(c, "load system prompt", err)
		return
	}
	c.JSON(http.StatusOK, systemPromptResponse(configuration))
}

func (handler *SettingsHandler) UpdateSystemPrompt(c *gin.Context) {
	userID, ok := authenticatedUserID(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxSystemPromptBodyBytes)
	var request UpdateSystemPromptRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "provide a valid systemPrompt string")
		return
	}
	if request.SystemPrompt == nil {
		writeError(c, http.StatusBadRequest, "systemPrompt is required")
		return
	}
	configuration, err := handler.service.Update(c.Request.Context(), userID, *request.SystemPrompt)
	if err != nil {
		handler.writeSystemPromptError(c, "update system prompt", err)
		return
	}
	c.JSON(http.StatusOK, systemPromptResponse(configuration))
}

func (handler *SettingsHandler) writeSystemPromptError(c *gin.Context, operation string, err error) {
	switch {
	case errors.Is(err, settingsdomain.ErrInvalidSystemPrompt):
		writeError(c, http.StatusBadRequest, "system prompt exceeds the maximum length")
	case errors.Is(err, settingsdomain.ErrUserNotFound):
		writeError(c, http.StatusUnauthorized, "authentication required")
	default:
		handler.logger.Error(operation, "error", err)
		writeError(c, http.StatusInternalServerError, "could not update system prompt settings")
	}
}

func systemPromptResponse(configuration settingsdomain.Configuration) SystemPromptSettingsResponse {
	return SystemPromptSettingsResponse{
		SystemPrompt:    configuration.SystemPrompt,
		UsesBasePrompt:  configuration.SystemPrompt == "",
		MaxPromptLength: settingsdomain.MaxSystemPromptCharacters,
	}
}
