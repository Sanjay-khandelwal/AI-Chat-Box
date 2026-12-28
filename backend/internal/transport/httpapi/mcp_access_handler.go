package httpapi

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	appmcpaccess "ai-chat-box/internal/application/mcpaccess"
	domain "ai-chat-box/internal/domain/mcpaccess"
	"ai-chat-box/internal/transport/httpapi/middleware"

	"github.com/gin-gonic/gin"
)

type MCPAccessHandler struct {
	service   appmcpaccess.Service
	serverURL string
	logger    *slog.Logger
}

type mcpAccessSettingsResponse struct {
	TokenConfigured bool   `json:"tokenConfigured"`
	MCPConfigured   bool   `json:"mcpConfigured"`
	AccessToken     string `json:"accessToken,omitempty"`
}

func NewMCPAccessHandler(service appmcpaccess.Service, serverURL string, logger *slog.Logger) *MCPAccessHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MCPAccessHandler{service: service, serverURL: serverURL, logger: logger}
}

func (handler *MCPAccessHandler) Get(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	configuration, err := handler.service.Get(c.Request.Context(), userID)
	if err != nil {
		handler.writeError(c, "load MCP access settings", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, mcpAccessSettingsResponse{
		TokenConfigured: configuration.TokenConfigured,
		MCPConfigured:   strings.TrimSpace(handler.serverURL) != "",
	})
}

func (handler *MCPAccessHandler) RotateToken(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if strings.TrimSpace(handler.serverURL) == "" {
		writeError(c, http.StatusServiceUnavailable, "MCP server is not configured")
		return
	}
	token, err := handler.service.RotateToken(c.Request.Context(), userID)
	if err != nil {
		handler.writeError(c, "rotate MCP access token", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, mcpAccessSettingsResponse{
		TokenConfigured: true,
		MCPConfigured:   true,
		AccessToken:     token,
	})
}

func (handler *MCPAccessHandler) Delete(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := handler.service.Delete(c.Request.Context(), userID); err != nil {
		handler.writeError(c, "revoke MCP access token", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (handler *MCPAccessHandler) writeError(c *gin.Context, operation string, err error) {
	switch {
	case errors.Is(err, domain.ErrUserNotFound):
		writeError(c, http.StatusUnauthorized, "authentication required")
	default:
		handler.logger.Error(operation, "error", err)
		writeError(c, http.StatusInternalServerError, "could not update MCP access settings")
	}
}
