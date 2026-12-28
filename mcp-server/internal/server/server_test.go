package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewHTTPHandlerRequiresResolver(t *testing.T) {
	resolverKey := strings.Repeat("r", 32)
	if _, err := NewHTTPHandler("", resolverKey, nil); err == nil {
		t.Fatal("NewHTTPHandler() accepted an empty resolver URL")
	}
	if _, err := NewHTTPHandler("http://127.0.0.1:8080/resolve", "short-key", nil); err == nil {
		t.Fatal("NewHTTPHandler() accepted a short resolver key")
	}
}

func TestHTTPHandlerRequiresPerUserBearerToken(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("resolver called without a user bearer token")
	}))
	defer resolver.Close()

	handler, err := NewHTTPHandler(resolver.URL, strings.Repeat("r", 32), nil)
	if err != nil {
		t.Fatalf("NewHTTPHandler() error = %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestResolveConnectionUsesResolverAndUserTokens(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", request.Method)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer per-user-token" {
			t.Errorf("Authorization = %q, want per-user bearer", got)
		}
		if got := request.Header.Get("X-MCP-Resolver-Key"); got != "internal-service-key" {
			t.Errorf("resolver key header = %q, want internal service key", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"databaseUrl":"postgres://reader:password@db.example.com/app"}`))
	}))
	defer resolver.Close()

	databaseURL, status, err := resolveConnection(
		context.Background(),
		resolver.URL,
		"internal-service-key",
		"per-user-token",
		resolver.Client(),
	)
	if err != nil {
		t.Fatalf("resolveConnection() error = %v", err)
	}
	if status != http.StatusOK {
		t.Fatalf("status = %d, want %d", status, http.StatusOK)
	}
	if databaseURL != "postgres://reader:password@db.example.com/app" {
		t.Fatal("resolver returned an unexpected database URL")
	}
}

func TestResolveConnectionRejectsInvalidUserToken(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		http.Error(writer, "invalid", http.StatusUnauthorized)
	}))
	defer resolver.Close()

	_, status, err := resolveConnection(
		context.Background(),
		resolver.URL,
		"internal-service-key",
		"invalid-token",
		resolver.Client(),
	)
	if status != http.StatusUnauthorized || err == nil {
		t.Fatalf("resolveConnection() = status %d, error %v; want unauthorized error", status, err)
	}
}

func TestResolveConnectionsCarriesSelectedSpreadsheet(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(
			`{"googleAccessToken":"short-lived-token","googleSpreadsheetId":"selected-sheet"}`,
		))
	}))
	defer resolver.Close()

	connections, status, err := resolveConnections(
		context.Background(),
		resolver.URL,
		"internal-service-key",
		"per-user-token",
		resolver.Client(),
	)
	if err != nil {
		t.Fatalf("resolveConnections() error = %v", err)
	}
	if status != http.StatusOK || connections.GoogleAccessToken != "short-lived-token" ||
		connections.GoogleSpreadsheetID != "selected-sheet" {
		t.Fatalf("resolved connections = %#v, status %d", connections, status)
	}
}

func TestResolveConnectionsRejectsGoogleTokenWithoutSelectedSpreadsheet(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"googleAccessToken":"short-lived-token"}`))
	}))
	defer resolver.Close()

	_, status, err := resolveConnections(
		context.Background(),
		resolver.URL,
		"internal-service-key",
		"per-user-token",
		resolver.Client(),
	)
	if err == nil || status != http.StatusBadGateway {
		t.Fatalf("resolveConnections() = status %d, error %v; want bad gateway", status, err)
	}
}

func TestResolveConnectionForUserUsesInternalIdentity(t *testing.T) {
	resolver := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.Header.Get(resolverUserIDHeader); got != "internal-user-id" {
			t.Errorf("user ID header = %q, want internal-user-id", got)
		}
		if got := request.Header.Get(resolverKeyHeader); got != "internal-service-key" {
			t.Errorf("resolver key header = %q, want internal service key", got)
		}
		if got := request.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want no user bearer token", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"databaseUrl":"postgres://reader:password@db.example.com/app"}`))
	}))
	defer resolver.Close()

	databaseURL, status, err := resolveConnectionForUser(
		context.Background(),
		resolver.URL,
		"internal-service-key",
		"internal-user-id",
		resolver.Client(),
	)
	if err != nil {
		t.Fatalf("resolveConnectionForUser() error = %v", err)
	}
	if status != http.StatusOK || databaseURL != "postgres://reader:password@db.example.com/app" {
		t.Fatalf("resolveConnectionForUser() = %q, status %d", databaseURL, status)
	}
}
