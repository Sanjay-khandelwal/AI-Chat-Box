package httpapi

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	appsheets "ai-chat-box/internal/application/googlesheets"
	appmcpaccess "ai-chat-box/internal/application/mcpaccess"
	appmcp "ai-chat-box/internal/application/postgresmcp"
	sheetsdomain "ai-chat-box/internal/domain/googlesheets"
	mcpaccessdomain "ai-chat-box/internal/domain/mcpaccess"
	domain "ai-chat-box/internal/domain/postgresmcp"
	"ai-chat-box/internal/transport/httpapi/middleware"
)

const (
	maxPostgresMCPSettingsBodyBytes = 8 << 10
	resolverKeyHeader               = "X-MCP-Resolver-Key"
	resolverUserIDHeader            = "X-MCP-User-ID"
	legacyResolverKeyHeader         = "X-Postgres-MCP-Resolver-Key"
	legacyResolverUserIDHeader      = "X-Postgres-MCP-User-ID"
)

type PostgresMCPSettingsHandler struct {
	service   appmcp.Service
	serverURL string
	logger    *slog.Logger
}

type PostgresMCPResolverHandler struct {
	service      appmcp.Service
	mcpAccess    appmcpaccess.Service
	googleSheets appsheets.Service
	resolverKey  string
	logger       *slog.Logger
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
	DatabaseURL         string `json:"databaseUrl,omitempty"`
	GoogleAccessToken   string `json:"googleAccessToken,omitempty"`
	GoogleSpreadsheetID string `json:"googleSpreadsheetId,omitempty"`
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
	mcpAccess appmcpaccess.Service,
	googleSheets appsheets.Service,
	resolverKey string,
	logger *slog.Logger,
) *PostgresMCPResolverHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &PostgresMCPResolverHandler{
		service: service, mcpAccess: mcpAccess, googleSheets: googleSheets,
		resolverKey: resolverKey, logger: logger,
	}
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
		firstNonEmptyHeader(c, resolverKeyHeader, legacyResolverKeyHeader),
		handler.resolverKey,
	) {
		writeError(c, http.StatusUnauthorized, "resolver authentication required")
		return
	}
	token, ok := bearerToken(c.GetHeader("Authorization"))
	var userID string
	var connectionURL string
	if ok {
		var accessErr error
		if handler.mcpAccess != nil {
			userID, accessErr = handler.mcpAccess.ResolveUserID(c.Request.Context(), token)
		}
		if accessErr == nil && userID != "" {
			connectionURL = handler.resolvePostgresConnection(c, userID)
			if c.IsAborted() {
				return
			}
		} else {
			if handler.mcpAccess != nil && accessErr != nil &&
				!errors.Is(accessErr, mcpaccessdomain.ErrInvalidToken) {
				handler.writeResolveError(c, accessErr)
				return
			}
			var err error
			connectionURL, err = handler.service.ResolveConnection(c.Request.Context(), token)
			if err == nil {
				userID, err = handler.service.ResolveUserID(c.Request.Context(), token)
			}
			if err != nil {
				handler.writeResolveError(c, err)
				return
			}
		}
	} else {
		userID = firstNonEmptyHeader(c, resolverUserIDHeader, legacyResolverUserIDHeader)
		if userID == "" {
			writeError(c, http.StatusUnauthorized, "MCP bearer token or internal user ID required")
			return
		}
		connectionURL = handler.resolvePostgresConnection(c, userID)
		if c.IsAborted() {
			return
		}
	}
	result := postgresMCPResolveResponse{DatabaseURL: connectionURL}
	if handler.googleSheets != nil {
		configuration, err := handler.googleSheets.ResolveConnection(c.Request.Context(), userID)
		if err == nil {
			result.GoogleAccessToken = configuration.AccessToken
			result.GoogleSpreadsheetID = configuration.SpreadsheetID
		} else if !errors.Is(err, sheetsdomain.ErrNotConnected) &&
			!errors.Is(err, sheetsdomain.ErrSpreadsheetNotPicked) &&
			!errors.Is(err, sheetsdomain.ErrUnavailable) {
			handler.logger.Warn("resolve Google Sheets access token", "error", err)
			if connectionURL == "" {
				writeError(c, http.StatusBadGateway, "could not resolve Google Sheets connection")
				return
			}
		}
	}
	if result.DatabaseURL == "" && (result.GoogleAccessToken == "" || result.GoogleSpreadsheetID == "") {
		writeError(c, http.StatusNotFound, "no MCP service is connected")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, result)
}

func (handler *PostgresMCPResolverHandler) resolvePostgresConnection(c *gin.Context, userID string) string {
	connectionURL, err := handler.service.ResolveConnectionForUser(c.Request.Context(), userID)
	if err == nil || errors.Is(err, domain.ErrConnectionMissing) || errors.Is(err, domain.ErrUnavailable) {
		return connectionURL
	}
	handler.writeResolveError(c, err)
	return ""
}

func (handler *PostgresMCPResolverHandler) writeResolveError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, mcpaccessdomain.ErrInvalidToken):
		writeError(c, http.StatusUnauthorized, "invalid MCP bearer token")
	case errors.Is(err, domain.ErrInvalidToken):
		writeError(c, http.StatusUnauthorized, "invalid MCP bearer token")
	case errors.Is(err, domain.ErrConnectionMissing):
		writeError(c, http.StatusNotFound, "PostgreSQL connection is not configured")
	case errors.Is(err, domain.ErrUnavailable):
		writeError(c, http.StatusServiceUnavailable, "MCP connection resolution is not configured")
	default:
		handler.logger.Error("resolve MCP connection", "error", err)
		writeError(c, http.StatusInternalServerError, "could not resolve MCP connection")
	}
}

func firstNonEmptyHeader(c *gin.Context, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(c.GetHeader(name)); value != "" {
			return value
		}
	}
	return ""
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
