package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"ai-chat-box/internal/transport/httpapi/middleware"
)

func TestGoogleSheetsSettingsReportsUserConnection(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewGoogleSheetsHandler(fakeGoogleSheetsService{}, nil, true)
	router := gin.New()
	router.GET("/settings", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-id")
		handler.Get(c)
	})

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/settings", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), `"configured":true`) ||
		!strings.Contains(response.Body.String(), `"serviceAccountEmail":"sheets@example.iam.gserviceaccount.com"`) {
		t.Fatalf("settings response omitted user connection status: %s", response.Body.String())
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("settings response is cacheable")
	}
}

func TestGoogleSheetsConnectNeverReturnsUploadedKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewGoogleSheetsHandler(fakeGoogleSheetsService{}, nil, true)
	router := gin.New()
	router.POST("/settings", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-id")
		handler.Connect(c)
	})
	key := `{"type":"service_account","private_key":"never-return-this"}`
	body, err := json.Marshal(connectGoogleSheetsRequest{CredentialsJSON: key})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(string(body)))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if strings.Contains(response.Body.String(), key) || strings.Contains(response.Body.String(), "never-return-this") {
		t.Fatal("response exposed the uploaded service-account key")
	}
	if !strings.Contains(response.Body.String(), "sheets@example.iam.gserviceaccount.com") {
		t.Fatal("response omitted the service-account email")
	}
}
