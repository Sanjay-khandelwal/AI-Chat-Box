package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-server/internal/postgres"
	"mcp-server/internal/tools"
)

const (
	maxMCPRequestBodyBytes  = 1 << 20
	maxResolverBodyBytes    = 8 << 10
	resolverKeyHeader       = "X-MCP-Resolver-Key"
	resolverUserIDHeader    = "X-MCP-User-ID"
	legacyResolverKeyHeader = "X-Postgres-MCP-Resolver-Key"
	legacyResolverIDHeader  = "X-Postgres-MCP-User-ID"
)

type databaseContextKey struct{}
type googleAccessTokenContextKey struct{}
type googleSpreadsheetIDContextKey struct{}

type resolveConnectionResponse struct {
	DatabaseURL         string `json:"databaseUrl"`
	GoogleAccessToken   string `json:"googleAccessToken"`
	GoogleSpreadsheetID string `json:"googleSpreadsheetId"`
}

func NewMCPServer(database *sql.DB, googleAccessToken ...string) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:        "ai-chat-box-mcp",
		Title:       "AI Chat Box MCP Server",
		Description: "PostgreSQL and Google Sheets tools",
		Version:     "1.0.0",
	}, nil)
	if database != nil {
		tools.NewPostgresTools(database).Register(server)
	}
	if len(googleAccessToken) > 1 &&
		strings.TrimSpace(googleAccessToken[0]) != "" &&
		strings.TrimSpace(googleAccessToken[1]) != "" {
		tools.NewGoogleSheetsTools(googleAccessToken[0], googleAccessToken[1]).Register(server)
	}
	return server
}

func NewHTTPHandler(resolverURL, resolverKey string, logger *slog.Logger) (http.Handler, error) {
	if err := validateResolverURL(resolverURL); err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(resolverKey)) < 32 {
		return nil, errors.New("MCP resolver key must contain at least 32 characters")
	}
	if logger == nil {
		logger = slog.Default()
	}

	client := &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(request *http.Request) *mcp.Server {
			database, _ := request.Context().Value(databaseContextKey{}).(*sql.DB)
			googleAccessToken, _ := request.Context().Value(googleAccessTokenContextKey{}).(string)
			googleSpreadsheetID, _ := request.Context().Value(googleSpreadsheetIDContextKey{}).(string)
			if database == nil && (googleAccessToken == "" || googleSpreadsheetID == "") {
				return nil
			}
			return NewMCPServer(database, googleAccessToken, googleSpreadsheetID)
		},
		&mcp.StreamableHTTPOptions{
			Logger:              logger,
			Stateless:           true,
			MaxRequestBodyBytes: maxMCPRequestBodyBytes,
		},
	)

	mux := http.NewServeMux()
	mux.Handle("/mcp", resolveUserConnections(resolverURL, resolverKey, client, mcpHandler))
	mux.HandleFunc("GET /healthz", func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("ok\n"))
	})
	return mux, nil
}

func validateResolverURL(value string) error {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("MCP resolver URL must be an absolute HTTPS URL or a loopback HTTP URL")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" {
		if strings.EqualFold(parsed.Hostname(), "localhost") {
			return nil
		}
		if address := net.ParseIP(parsed.Hostname()); address != nil && address.IsLoopback() {
			return nil
		}
	}
	return errors.New("MCP resolver URL must use HTTPS except for loopback development")
}

func resolveUserConnections(
	resolverURL string,
	resolverKey string,
	client *http.Client,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		userToken, ok := bearerToken(request.Header.Get("Authorization"))
		if !ok {
			userID := firstHeader(request, resolverUserIDHeader, legacyResolverIDHeader)
			resolverKeyValue := firstHeader(request, resolverKeyHeader, legacyResolverKeyHeader)
			if userID == "" || !equalSecret(resolverKeyValue, resolverKey) {
				http.Error(writer, "MCP bearer token required", http.StatusUnauthorized)
				return
			}
		}

		userID := firstHeader(request, resolverUserIDHeader, legacyResolverIDHeader)
		var connections resolveConnectionResponse
		var status int
		var err error
		if userToken != "" {
			connections, status, err = resolveConnections(
				request.Context(), resolverURL, resolverKey, userToken, client,
			)
		} else {
			connections, status, err = resolveConnectionsForUser(
				request.Context(), resolverURL, resolverKey, userID, client,
			)
		}
		if err != nil {
			http.Error(writer, "could not resolve MCP connections", status)
			return
		}

		var database *sql.DB
		if connections.DatabaseURL != "" {
			connectContext, cancelConnect := context.WithTimeout(request.Context(), 8*time.Second)
			database, err = postgres.Open(connectContext, connections.DatabaseURL)
			cancelConnect()
			if err != nil {
				http.Error(writer, "could not connect to the configured PostgreSQL database", http.StatusBadGateway)
				return
			}
			defer database.Close()
		}

		request = request.WithContext(context.WithValue(request.Context(), databaseContextKey{}, database))
		request = request.WithContext(context.WithValue(request.Context(), googleAccessTokenContextKey{}, connections.GoogleAccessToken))
		request = request.WithContext(context.WithValue(request.Context(), googleSpreadsheetIDContextKey{}, connections.GoogleSpreadsheetID))
		writer.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(writer, request)
	})
}

func resolveConnection(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userToken string,
	client *http.Client,
) (string, int, error) {
	connections, status, err := resolveConnections(ctx, resolverURL, resolverKey, userToken, client)
	return connections.DatabaseURL, status, err
}

func resolveConnectionForUser(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userID string,
	client *http.Client,
) (string, int, error) {
	connections, status, err := resolveConnectionsForUser(ctx, resolverURL, resolverKey, userID, client)
	return connections.DatabaseURL, status, err
}

func resolveConnections(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userToken string,
	client *http.Client,
) (resolveConnectionResponse, int, error) {
	return resolveConnectionsWithIdentity(ctx, resolverURL, resolverKey, userToken, "", client)
}

func resolveConnectionsForUser(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userID string,
	client *http.Client,
) (resolveConnectionResponse, int, error) {
	return resolveConnectionsWithIdentity(ctx, resolverURL, resolverKey, "", userID, client)
}

func resolveConnectionsWithIdentity(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userToken string,
	userID string,
	client *http.Client,
) (resolveConnectionResponse, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, resolverURL, nil)
	if err != nil {
		return resolveConnectionResponse{}, http.StatusBadGateway, fmt.Errorf("create MCP connection resolver request: %w", err)
	}
	if userToken != "" {
		request.Header.Set("Authorization", "Bearer "+userToken)
	} else {
		request.Header.Set(resolverUserIDHeader, userID)
	}
	request.Header.Set(resolverKeyHeader, resolverKey)

	response, err := client.Do(request)
	if err != nil {
		return resolveConnectionResponse{}, http.StatusBadGateway, fmt.Errorf("call MCP connection resolver: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return resolveConnectionResponse{}, http.StatusUnauthorized, errors.New("MCP authentication was rejected")
		}
		return resolveConnectionResponse{}, http.StatusBadGateway, fmt.Errorf("MCP connection resolver returned status %d", response.StatusCode)
	}

	var result resolveConnectionResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResolverBodyBytes)).Decode(&result); err != nil {
		return resolveConnectionResponse{}, http.StatusBadGateway, fmt.Errorf("decode MCP connection resolver response: %w", err)
	}
	if result.DatabaseURL == "" && (result.GoogleAccessToken == "" || result.GoogleSpreadsheetID == "") {
		return resolveConnectionResponse{}, http.StatusBadGateway, errors.New("MCP connection resolver returned no configured connections")
	}
	return result, http.StatusOK, nil
}

func equalSecret(provided, expected string) bool {
	providedHash := sha256.Sum256([]byte(provided))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) == 1
}

func firstHeader(request *http.Request, names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(request.Header.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func bearerToken(value string) (string, bool) {
	scheme, token, found := strings.Cut(value, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.Contains(token, " ") {
		return "", false
	}
	return token, true
}
