package httpapi

import (
	"errors"
	"log/slog"
	"net/http"

	appsheets "ai-chat-box/internal/application/googlesheets"
	domain "ai-chat-box/internal/domain/googlesheets"
	"ai-chat-box/internal/transport/httpapi/middleware"

	"github.com/gin-gonic/gin"
)

const (
	maxGoogleSheetsSettingsBodyBytes = 72 << 10
	maxGoogleSheetsPageTokenBytes    = 4096
)

type GoogleSheetsHandler struct {
	service       appsheets.Service
	mcpConfigured bool
	logger        *slog.Logger
}

type googleSheetsSettingsResponse struct {
	MCPConfigured       bool   `json:"mcpConfigured"`
	Configured          bool   `json:"configured"`
	Connected           bool   `json:"connected"`
	ServiceAccountEmail string `json:"serviceAccountEmail,omitempty"`
	SpreadsheetID       string `json:"spreadsheetId,omitempty"`
	SpreadsheetName     string `json:"spreadsheetName,omitempty"`
}

type connectGoogleSheetsRequest struct {
	CredentialsJSON string `json:"credentialsJson"`
}

type selectGoogleSpreadsheetRequest struct {
	SpreadsheetID string `json:"spreadsheetId"`
}

type googleSpreadsheetResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type googleSpreadsheetPageResponse struct {
	Spreadsheets  []googleSpreadsheetResponse `json:"spreadsheets"`
	NextPageToken string                      `json:"nextPageToken,omitempty"`
}

func NewGoogleSheetsHandler(
	service appsheets.Service,
	logger *slog.Logger,
	mcpConfigured bool,
) *GoogleSheetsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &GoogleSheetsHandler{
		service: service, mcpConfigured: mcpConfigured, logger: logger,
	}
}

func (handler *GoogleSheetsHandler) Get(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	c.Header("Cache-Control", "no-store")
	if !handler.enabled() {
		c.JSON(http.StatusOK, googleSheetsSettingsResponse{MCPConfigured: handler.mcpConfigured})
		return
	}
	configuration, err := handler.service.Get(c.Request.Context(), userID)
	if err != nil {
		handler.writeServiceError(c, "load Google Sheets settings", err)
		return
	}
	c.JSON(http.StatusOK, googleSheetsSettingsResponse{
		MCPConfigured:       handler.mcpConfigured,
		Configured:          configuration.Configured,
		Connected:           configuration.Connected,
		ServiceAccountEmail: configuration.ServiceAccountEmail,
		SpreadsheetID:       configuration.SpreadsheetID,
		SpreadsheetName:     configuration.SpreadsheetName,
	})
}

func (handler *GoogleSheetsHandler) Connect(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if !handler.enabled() {
		writeError(c, http.StatusServiceUnavailable, "Google Sheets MCP is not configured")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxGoogleSheetsSettingsBodyBytes)
	var request connectGoogleSheetsRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		if isMaxBytesError(err) {
			writeError(c, http.StatusRequestEntityTooLarge, "service-account key file is too large")
			return
		}
		writeError(c, http.StatusBadRequest, "provide a valid service-account JSON key")
		return
	}
	configuration, err := handler.service.Connect(c.Request.Context(), userID, []byte(request.CredentialsJSON))
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidCredentials):
			writeError(c, http.StatusUnprocessableEntity, "Google rejected this service-account key; check that it is valid and enabled")
		case errors.Is(err, domain.ErrGoogleAPIUnavailable):
			writeError(c, http.StatusBadGateway, "Google Drive API is unavailable; enable it in the service account's Cloud project")
		case errors.Is(err, domain.ErrUnavailable), errors.Is(err, domain.ErrUserNotFound):
			handler.writeServiceError(c, "connect Google Sheets service account", err)
		default:
			handler.logger.Warn("verify Google service-account key", "error", err)
			writeError(c, http.StatusBadGateway, "could not verify the service account with Google; check API access and try again")
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, googleSheetsSettingsResponse{
		MCPConfigured:       handler.mcpConfigured,
		Configured:          configuration.Configured,
		Connected:           configuration.Connected,
		ServiceAccountEmail: configuration.ServiceAccountEmail,
		SpreadsheetID:       configuration.SpreadsheetID,
		SpreadsheetName:     configuration.SpreadsheetName,
	})
}

func (handler *GoogleSheetsHandler) ListSpreadsheets(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if !handler.enabled() {
		writeError(c, http.StatusServiceUnavailable, "Google Sheets MCP is not configured")
		return
	}
	pageToken := c.Query("pageToken")
	if len(pageToken) > maxGoogleSheetsPageTokenBytes {
		writeError(c, http.StatusBadRequest, "invalid spreadsheet page token")
		return
	}
	page, err := handler.service.ListSpreadsheets(c.Request.Context(), userID, pageToken)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrNotConnected):
			writeError(c, http.StatusConflict, "upload a service-account key before listing spreadsheets")
		case errors.Is(err, domain.ErrUserNotFound):
			writeError(c, http.StatusUnauthorized, "authentication required")
		case errors.Is(err, domain.ErrGoogleAPIUnavailable):
			writeError(c, http.StatusBadGateway, "Google Drive API is unavailable; enable it and confirm the key has access")
		case errors.Is(err, domain.ErrInvalidCredentials):
			writeError(c, http.StatusUnprocessableEntity, "the saved service-account key is no longer valid")
		default:
			handler.logger.Warn("list Google spreadsheets", "error", err)
			writeError(c, http.StatusBadGateway, "could not list spreadsheets; check that the Drive API is enabled and sheets are shared with the service account")
		}
		return
	}
	response := googleSpreadsheetPageResponse{NextPageToken: page.NextPageToken}
	for _, spreadsheet := range page.Spreadsheets {
		response.Spreadsheets = append(response.Spreadsheets, googleSpreadsheetResponse{
			ID: spreadsheet.ID, Name: spreadsheet.Name,
		})
	}
	if response.Spreadsheets == nil {
		response.Spreadsheets = []googleSpreadsheetResponse{}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, response)
}

func (handler *GoogleSheetsHandler) SelectSpreadsheet(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if !handler.enabled() {
		writeError(c, http.StatusServiceUnavailable, "Google Sheets MCP is not configured")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10)
	var request selectGoogleSpreadsheetRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		if isMaxBytesError(err) {
			writeError(c, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeError(c, http.StatusBadRequest, "select a valid spreadsheet")
		return
	}
	configuration, err := handler.service.SelectSpreadsheet(
		c.Request.Context(), userID, request.SpreadsheetID,
	)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrSpreadsheetNotFound):
			writeError(c, http.StatusNotFound, "spreadsheet is unavailable to this service account")
		case errors.Is(err, domain.ErrNotConnected):
			writeError(c, http.StatusConflict, "upload a service-account key before selecting a spreadsheet")
		case errors.Is(err, domain.ErrUserNotFound):
			writeError(c, http.StatusUnauthorized, "authentication required")
		case errors.Is(err, domain.ErrInvalidCredentials):
			writeError(c, http.StatusUnprocessableEntity, "the saved service-account key is no longer valid")
		case errors.Is(err, domain.ErrGoogleAPIUnavailable):
			writeError(c, http.StatusBadGateway, "Google Sheets API is unavailable; enable it in the service account's Cloud project")
		default:
			handler.logger.Warn("select Google spreadsheet", "error", err)
			writeError(c, http.StatusBadGateway, "could not connect that spreadsheet")
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, googleSheetsSettingsResponse{
		MCPConfigured:       handler.mcpConfigured,
		Configured:          configuration.Configured,
		Connected:           configuration.Connected,
		ServiceAccountEmail: configuration.ServiceAccountEmail,
		SpreadsheetID:       configuration.SpreadsheetID,
		SpreadsheetName:     configuration.SpreadsheetName,
	})
}

func (handler *GoogleSheetsHandler) Delete(c *gin.Context) {
	userID, ok := middleware.AuthenticatedUserID(c)
	if !ok {
		writeError(c, http.StatusUnauthorized, "authentication required")
		return
	}
	if !handler.enabled() {
		writeError(c, http.StatusServiceUnavailable, "Google Sheets MCP is not configured")
		return
	}
	if err := handler.service.Delete(c.Request.Context(), userID); err != nil {
		handler.writeServiceError(c, "disconnect Google Sheets", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (handler *GoogleSheetsHandler) enabled() bool {
	return handler.service != nil && handler.service.Enabled() && handler.mcpConfigured
}

func (handler *GoogleSheetsHandler) writeServiceError(c *gin.Context, operation string, err error) {
	switch {
	case errors.Is(err, domain.ErrUnavailable):
		writeError(c, http.StatusServiceUnavailable, "Google Sheets MCP is not configured")
	case errors.Is(err, domain.ErrUserNotFound):
		writeError(c, http.StatusUnauthorized, "authentication required")
	case errors.Is(err, domain.ErrNotConnected):
		writeError(c, http.StatusConflict, "connect a Google service account first")
	case errors.Is(err, domain.ErrInvalidCredentials):
		writeError(c, http.StatusUnprocessableEntity, "the saved service-account key is no longer valid")
	default:
		handler.logger.Error(operation, "error", err)
		writeError(c, http.StatusInternalServerError, "could not update Google Sheets connection")
	}
}
