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

	"postgres-mcp/internal/postgres"
	"postgres-mcp/internal/tools"
)

const (
	maxMCPRequestBodyBytes = 1 << 20
	maxResolverBodyBytes   = 8 << 10
	resolverKeyHeader      = "X-Postgres-MCP-Resolver-Key"
	resolverUserIDHeader   = "X-Postgres-MCP-User-ID"
)

type databaseContextKey struct{}

type resolveConnectionResponse struct {
	DatabaseURL string `json:"databaseUrl"`
}

func NewMCPServer(database *sql.DB) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:        "postgres-mcp",
		Title:       "PostgreSQL MCP Server",
		Description: "Read-only PostgreSQL schema and query tools",
		Version:     "1.0.0",
	}, nil)
	tools.NewPostgresTools(database).Register(server)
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
			if database == nil {
				return nil
			}
			return NewMCPServer(database)
		},
		&mcp.StreamableHTTPOptions{
			Logger:              logger,
			Stateless:           true,
			MaxRequestBodyBytes: maxMCPRequestBodyBytes,
		},
	)

	mux := http.NewServeMux()
	mux.Handle("/mcp", resolveUserDatabase(resolverURL, resolverKey, client, mcpHandler))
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

func resolveUserDatabase(
	resolverURL string,
	resolverKey string,
	client *http.Client,
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		userToken, ok := bearerToken(request.Header.Get("Authorization"))
		if !ok {
			userID := strings.TrimSpace(request.Header.Get(resolverUserIDHeader))
			if userID == "" || !equalSecret(request.Header.Get(resolverKeyHeader), resolverKey) {
				http.Error(writer, "MCP bearer token required", http.StatusUnauthorized)
				return
			}
		}

		userID := strings.TrimSpace(request.Header.Get(resolverUserIDHeader))
		var databaseURL string
		var status int
		var err error
		if userToken != "" {
			databaseURL, status, err = resolveConnection(
				request.Context(), resolverURL, resolverKey, userToken, client,
			)
		} else {
			databaseURL, status, err = resolveConnectionForUser(
				request.Context(), resolverURL, resolverKey, userID, client,
			)
		}
		if err != nil {
			http.Error(writer, "could not resolve PostgreSQL connection", status)
			return
		}

		connectContext, cancelConnect := context.WithTimeout(request.Context(), 8*time.Second)
		database, err := postgres.Open(connectContext, databaseURL)
		cancelConnect()
		if err != nil {
			http.Error(writer, "could not connect to the configured PostgreSQL database", http.StatusBadGateway)
			return
		}
		defer database.Close()

		request = request.WithContext(context.WithValue(request.Context(), databaseContextKey{}, database))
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
	return resolveConnectionWithIdentity(ctx, resolverURL, resolverKey, userToken, "", client)
}

func resolveConnectionForUser(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userID string,
	client *http.Client,
) (string, int, error) {
	return resolveConnectionWithIdentity(ctx, resolverURL, resolverKey, "", userID, client)
}

func resolveConnectionWithIdentity(
	ctx context.Context,
	resolverURL string,
	resolverKey string,
	userToken string,
	userID string,
	client *http.Client,
) (string, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, resolverURL, nil)
	if err != nil {
		return "", http.StatusBadGateway, fmt.Errorf("create MCP connection resolver request: %w", err)
	}
	if userToken != "" {
		request.Header.Set("Authorization", "Bearer "+userToken)
	} else {
		request.Header.Set(resolverUserIDHeader, userID)
	}
	request.Header.Set(resolverKeyHeader, resolverKey)

	response, err := client.Do(request)
	if err != nil {
		return "", http.StatusBadGateway, fmt.Errorf("call MCP connection resolver: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
			return "", http.StatusUnauthorized, errors.New("MCP authentication was rejected")
		}
		return "", http.StatusBadGateway, fmt.Errorf("MCP connection resolver returned status %d", response.StatusCode)
	}

	var result resolveConnectionResponse
	if err := json.NewDecoder(io.LimitReader(response.Body, maxResolverBodyBytes)).Decode(&result); err != nil {
		return "", http.StatusBadGateway, fmt.Errorf("decode MCP connection resolver response: %w", err)
	}
	if result.DatabaseURL == "" {
		return "", http.StatusBadGateway, errors.New("MCP connection resolver returned an empty connection")
	}
	return result.DatabaseURL, http.StatusOK, nil
}

func equalSecret(provided, expected string) bool {
	providedHash := sha256.Sum256([]byte(provided))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) == 1
}

func bearerToken(value string) (string, bool) {
	scheme, token, found := strings.Cut(value, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.Contains(token, " ") {
		return "", false
	}
	return token, true
}
