package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	appmcp "ai-chat-box/internal/application/postgresmcp"
	domain "ai-chat-box/internal/domain/postgresmcp"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

const (
	maxPostgresMCPSettingsBodyBytes = 8 << 10
	resolverKeyHeader               = "X-Postgres-MCP-Resolver-Key"
	resolverUserIDHeader            = "X-Postgres-MCP-User-ID"
)

type PostgresMCPSettingsHandler struct {
	service   appmcp.Service
	serverURL string
	logger    *slog.Logger
}

type PostgresMCPResolverHandler struct {
	service     appmcp.Service
	resolverKey string
	logger      *slog.Logger
}

type savePostgresMCPConnectionRequest struct {
	DatabaseURL string `json:"databaseUrl"`
}

type postgresMCPSettingsResponse struct {
	Connected       bool   `json:"connected"`
	TokenConfigured bool   `json:"tokenConfigured"`
	MCPConfigured   bool   `json:"mcpConfigured"`
	AccessToken     string `json:"accessToken,omitempty"`
}

type postgresMCPResolveResponse struct {
	DatabaseURL string `json:"databaseUrl"`
}

func NewPostgresMCPSettingsHandler(
	service appmcp.Service,
	serverURL string,
	logger *slog.Logger,
) *PostgresMCPSettingsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &PostgresMCPSettingsHandler{service: service, serverURL: serverURL, logger: logger}
}

func NewPostgresMCPResolverHandler(
	service appmcp.Service,
	resolverKey string,
	logger *slog.Logger,
) *PostgresMCPResolverHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &PostgresMCPResolverHandler{service: service, resolverKey: resolverKey, logger: logger}
}

func (handler *PostgresMCPSettingsHandler) Get(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	configuration, err := handler.service.Get(c.Request.Context(), userID)
	if err != nil {
		handler.writeError(c, "load PostgreSQL MCP settings", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, postgresMCPSettingsResponse{
		Connected:       configuration.Connected,
		TokenConfigured: configuration.TokenConfigured,
		MCPConfigured:   strings.TrimSpace(handler.serverURL) != "",
	})
}

func (handler *PostgresMCPSettingsHandler) Save(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPostgresMCPSettingsBodyBytes)
	var request savePostgresMCPConnectionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		if isMaxBytesError(err) {
			writeError(c, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeError(c, http.StatusBadRequest, "provide a valid PostgreSQL connection URL")
		return
	}
	if request.DatabaseURL == "" {
		writeError(c, http.StatusBadRequest, "provide a valid PostgreSQL connection URL")
		return
	}
	configuration, token, err := handler.service.SetConnection(c.Request.Context(), userID, request.DatabaseURL)
	if err != nil {
		handler.writeError(c, "save PostgreSQL MCP connection", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, postgresMCPSettingsResponse{
		Connected:       configuration.Connected,
		TokenConfigured: configuration.TokenConfigured,
		MCPConfigured:   strings.TrimSpace(handler.serverURL) != "",
		AccessToken:     token,
	})
}

func (handler *PostgresMCPSettingsHandler) RotateToken(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	token, err := handler.service.RotateToken(c.Request.Context(), userID)
	if err != nil {
		handler.writeError(c, "rotate PostgreSQL MCP token", err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, postgresMCPSettingsResponse{
		Connected:       true,
		TokenConfigured: true,
		MCPConfigured:   strings.TrimSpace(handler.serverURL) != "",
		AccessToken:     token,
	})
}

func (handler *PostgresMCPSettingsHandler) Delete(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if err := handler.service.Delete(c.Request.Context(), userID); err != nil {
		handler.writeError(c, "delete PostgreSQL MCP connection", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (handler *PostgresMCPResolverHandler) Resolve(c *gin.Context) {
	if handler.resolverKey == "" || !validResolverKey(
		c.GetHeader(resolverKeyHeader),
		handler.resolverKey,
	) {
		writeError(c, http.StatusUnauthorized, "resolver authentication required")
		return
	}
	token, ok := bearerToken(c.GetHeader("Authorization"))
	var connectionURL string
	var err error
	if ok {
		connectionURL, err = handler.service.ResolveConnection(c.Request.Context(), token)
	} else {
		userID := strings.TrimSpace(c.GetHeader(resolverUserIDHeader))
		if userID == "" {
			writeError(c, http.StatusUnauthorized, "MCP bearer token or internal user ID required")
			return
		}
		connectionURL, err = handler.service.ResolveConnectionForUser(c.Request.Context(), userID)
	}
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidToken):
			writeError(c, http.StatusUnauthorized, "invalid MCP bearer token")
		case errors.Is(err, domain.ErrConnectionMissing):
			writeError(c, http.StatusNotFound, "PostgreSQL connection is not configured")
		case errors.Is(err, domain.ErrUnavailable):
			writeError(c, http.StatusServiceUnavailable, "PostgreSQL MCP is not configured")
		default:
			handler.logger.Error("resolve PostgreSQL MCP connection", "error", err)
			writeError(c, http.StatusInternalServerError, "could not resolve PostgreSQL connection")
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, postgresMCPResolveResponse{DatabaseURL: connectionURL})
}

func (handler *PostgresMCPSettingsHandler) writeError(c *gin.Context, operation string, err error) {
	switch {
	case errors.Is(err, domain.ErrInvalidConnection):
		writeError(c, http.StatusBadRequest, "provide a valid PostgreSQL connection URL")
	case errors.Is(err, domain.ErrConnectionFailed):
		handler.logger.Warn(operation, "error", err)
		writeError(c, http.StatusUnprocessableEntity, "could not connect to that PostgreSQL database")
	case errors.Is(err, domain.ErrUserNotFound):
		writeError(c, http.StatusUnauthorized, "authentication required")
	case errors.Is(err, domain.ErrConnectionMissing):
		writeError(c, http.StatusConflict, "connect a PostgreSQL database before rotating the MCP token")
	case errors.Is(err, domain.ErrUnavailable):
		writeError(c, http.StatusServiceUnavailable, "PostgreSQL MCP settings are not configured")
	default:
		handler.logger.Error(operation, "error", err)
		writeError(c, http.StatusInternalServerError, "could not update PostgreSQL MCP settings")
	}
}

func bearerToken(value string) (string, bool) {
	scheme, token, found := strings.Cut(value, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.Contains(token, " ") {
		return "", false
	}
	return token, true
}

func validResolverKey(provided, expected string) bool {
	providedHash := sha256.Sum256([]byte(provided))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) == 1
}
