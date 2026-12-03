package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appsheets "ai-chat-box/internal/application/googlesheets"
	appmcpaccess "ai-chat-box/internal/application/mcpaccess"
	sheetsdomain "ai-chat-box/internal/domain/googlesheets"
	mcpaccessdomain "ai-chat-box/internal/domain/mcpaccess"
	domain "ai-chat-box/internal/domain/postgresmcp"
	"ai-chat-box/internal/transport/httpapi/middleware"

	"github.com/gin-gonic/gin"
)

type fakePostgresMCPService struct {
	configuration  domain.Configuration
	databaseURL    string
	token          string
	resolvedURL    string
	resolvedUserID string
}

func (service *fakePostgresMCPService) Get(context.Context, string) (domain.Configuration, error) {
	return service.configuration, nil
}

func (service *fakePostgresMCPService) SetConnection(
	_ context.Context,
	_ string,
	databaseURL string,
) (domain.Configuration, string, error) {
	service.databaseURL = databaseURL
	return domain.Configuration{Connected: true, TokenConfigured: true}, service.token, nil
}

func (service *fakePostgresMCPService) RotateToken(context.Context, string) (string, error) {
	return service.token, nil
}

func (service *fakePostgresMCPService) Delete(context.Context, string) error {
	service.configuration = domain.Configuration{}
	return nil
}

func (service *fakePostgresMCPService) ResolveConnection(context.Context, string) (string, error) {
	return service.resolvedURL, nil
}

func (service *fakePostgresMCPService) ResolveUserID(context.Context, string) (string, error) {
	return "resolved-user-id", nil
}

func (service *fakePostgresMCPService) ResolveConnectionForUser(
	_ context.Context,
	userID string,
) (string, error) {
	service.resolvedUserID = userID
	return service.resolvedURL, nil
}

type fakeMCPAccessService struct{}

func (fakeMCPAccessService) Get(context.Context, string) (mcpaccessdomain.Configuration, error) {
	return mcpaccessdomain.Configuration{TokenConfigured: true}, nil
}

func (fakeMCPAccessService) RotateToken(context.Context, string) (string, error) {
	return "test-token", nil
}

func (fakeMCPAccessService) ResolveUserID(context.Context, string) (string, error) {
	return "sheets-only-user", nil
}

func (fakeMCPAccessService) Delete(context.Context, string) error { return nil }

type fakeGoogleSheetsService struct{}

func (fakeGoogleSheetsService) Enabled() bool { return true }

func (fakeGoogleSheetsService) Get(context.Context, string) (sheetsdomain.Configuration, error) {
	return sheetsdomain.Configuration{
		Configured: true, Connected: true, ServiceAccountEmail: "sheets@example.iam.gserviceaccount.com",
		SpreadsheetID: "selected-sheet", SpreadsheetName: "Test sheet",
	}, nil
}

func (fakeGoogleSheetsService) Connect(
	context.Context, string, []byte,
) (sheetsdomain.Configuration, error) {
	return sheetsdomain.Configuration{
		Configured: true, ServiceAccountEmail: "sheets@example.iam.gserviceaccount.com",
	}, nil
}

func (fakeGoogleSheetsService) ListSpreadsheets(
	context.Context, string, string,
) (sheetsdomain.SpreadsheetPage, error) {
	return sheetsdomain.SpreadsheetPage{}, nil
}

func (fakeGoogleSheetsService) SelectSpreadsheet(
	context.Context, string, string,
) (sheetsdomain.Configuration, error) {
	return sheetsdomain.Configuration{}, nil
}

func (fakeGoogleSheetsService) ResolveConnection(context.Context, string) (sheetsdomain.MCPConfiguration, error) {
	return sheetsdomain.MCPConfiguration{
		AccessToken: "short-lived-google-access-token", SpreadsheetID: "selected-sheet",
	}, nil
}

func (fakeGoogleSheetsService) Delete(context.Context, string) error { return nil }

var _ appsheets.Service = fakeGoogleSheetsService{}
var _ appmcpaccess.Service = fakeMCPAccessService{}

func TestSavePostgresMCPConnectionDoesNotReturnDatabaseURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &fakePostgresMCPService{token: "one-time-token"}
	handler := NewPostgresMCPSettingsHandler(service, "https://mcp.example.com/mcp", slog.Default())
	router := gin.New()
	router.PUT("/settings", func(c *gin.Context) {
		c.Set(middleware.AuthenticatedUserIDKey, "user-id")
		handler.Save(c)
	})

	databaseURL := "postgres://reader:password@db.example.com:5432/app"
	request := httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(
		`{"databaseUrl":"`+databaseURL+`"}`,
	))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if strings.Contains(response.Body.String(), databaseURL) {
		t.Fatal("response exposed the saved database URL")
	}
	if strings.Contains(response.Body.String(), "serverUrl") || strings.Contains(response.Body.String(), "https://mcp.example.com/mcp") {
		t.Fatal("response exposed the MCP server URL")
	}
	if !strings.Contains(response.Body.String(), `"mcpConfigured":true`) {
		t.Fatal("response did not indicate that the MCP service is configured")
	}
	if !strings.Contains(response.Body.String(), "one-time-token") {
		t.Fatal("response did not include the new one-time MCP token")
	}
	if service.databaseURL != databaseURL {
		t.Fatal("service did not receive the user's database URL")
	}
}

func TestGetPostgresMCPSettingsDoesNotExposeServerURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	serverURL := "https://mcp.example.com/mcp"
	handler := NewPostgresMCPSettingsHandler(&fakePostgresMCPService{}, serverURL, slog.Default())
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
	if strings.Contains(response.Body.String(), serverURL) || strings.Contains(response.Body.String(), "serverUrl") {
		t.Fatalf("settings response exposed the MCP server URL: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"mcpConfigured":true`) {
		t.Fatalf("settings response did not indicate MCP configuration: %s", response.Body.String())
	}
}

func TestPostgresMCPResolverRequiresInternalAndUserTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service := &fakePostgresMCPService{resolvedURL: "postgres://reader:password@db.example.com/app"}
	handler := NewPostgresMCPResolverHandler(service, nil, nil, strings.Repeat("r", 32), slog.Default())
	router := gin.New()
	router.POST("/resolve", handler.Resolve)

	request := httptest.NewRequest(http.MethodPost, "/resolve", nil)
	request.Header.Set(resolverKeyHeader, strings.Repeat("r", 32))
	request.Header.Set("Authorization", "Bearer user-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), service.resolvedURL) {
		t.Fatal("resolver response did not contain the user's connection for the MCP service")
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("resolver response is cacheable")
	}

	request = httptest.NewRequest(http.MethodPost, "/resolve", nil)
	request.Header.Set("Authorization", "Bearer user-token")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("missing internal resolver key: status = %d, want %d", response.Code, http.StatusUnauthorized)
	}

	request = httptest.NewRequest(http.MethodPost, "/resolve", nil)
	request.Header.Set(resolverKeyHeader, strings.Repeat("r", 32))
	request.Header.Set(resolverUserIDHeader, "internal-user-id")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("internal user resolution: status = %d, want %d", response.Code, http.StatusOK)
	}
	if service.resolvedUserID != "internal-user-id" {
		t.Fatalf("resolved user ID = %q, want internal-user-id", service.resolvedUserID)
	}
}

func TestMCPResolverSupportsGoogleSheetsOnlyBearerToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewPostgresMCPResolverHandler(
		&fakePostgresMCPService{},
		fakeMCPAccessService{},
		fakeGoogleSheetsService{},
		strings.Repeat("r", 32),
		slog.Default(),
	)
	router := gin.New()
	router.POST("/resolve", handler.Resolve)
	request := httptest.NewRequest(http.MethodPost, "/resolve", nil)
	request.Header.Set(resolverKeyHeader, strings.Repeat("r", 32))
	request.Header.Set("Authorization", "Bearer external-mcp-token")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"googleAccessToken":"short-lived-google-access-token"`) {
		t.Fatalf("resolver did not include the connected Sheets token: %s", response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"googleSpreadsheetId":"selected-sheet"`) {
		t.Fatalf("resolver did not include the selected spreadsheet ID: %s", response.Body.String())
	}
	if strings.Contains(response.Body.String(), "databaseUrl") {
		t.Fatalf("resolver included a PostgreSQL connection for a Sheets-only user: %s", response.Body.String())
	}
}
