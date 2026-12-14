package httpapi

import (
	"log/slog"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRouterRegistersSystemPromptSettingsEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := NewRouter(
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		[]string{"http://localhost:5173"}, slog.Default(),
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
		"POST /executions",
		"POST /audio/transcriptions",
		"POST /internal/mcp/resolve",
		"POST /internal/postgres-mcp/resolve",
	} {
		if !routes[route] {
			t.Errorf("router does not register %s", route)
		}
	}
}
