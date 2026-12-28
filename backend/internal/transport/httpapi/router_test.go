package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	applicationvoice "ai-chat-box/internal/application/voice"
	"github.com/gin-gonic/gin"
)

func TestRouterRegistersSystemPromptSettingsEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	voiceHandler := NewVoiceHandler(
		&mockVoiceProcessor{segments: make(chan audioSegment, 1)},
		slog.Default(),
		1024,
		16_000,
		[]string{"http://localhost:5173"},
		&mockVoicePreviewSynthesizer{},
		applicationvoice.DefaultVoiceID,
	)
	router := NewRouter(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		[]string{"http://localhost:5173"}, slog.Default(),
		voiceHandler,
	)

	routes := make(map[string]bool)
	for _, route := range router.Routes() {
		routes[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /settings/system-prompt",
		"PUT /settings/system-prompt",
		"GET /settings/postgres-connection",
		"PUT /settings/postgres-connection",
		"POST /settings/postgres-connection/token",
		"DELETE /settings/postgres-connection",
		"GET /settings/google-sheets",
		"POST /settings/google-sheets",
		"GET /settings/google-sheets/spreadsheets",
		"PUT /settings/google-sheets/spreadsheet",
		"DELETE /settings/google-sheets",
		"GET /settings/mcp-access",
		"POST /settings/mcp-access/token",
		"DELETE /settings/mcp-access/token",
		"GET /voice/options",
		"POST /voice/preview",
		"POST /executions",
		"POST /audio/transcriptions",
		"GET /voice/ws",
		"POST /internal/mcp/resolve",
		"POST /internal/postgres-mcp/resolve",
	} {
		if !routes[route] {
			t.Errorf("router does not register %s", route)
		}
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/voice/ws", nil))
	if response.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated voice session status = %d, want 401", response.Code)
	}
}
