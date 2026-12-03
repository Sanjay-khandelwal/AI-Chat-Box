package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"postgres-mcp/internal/postgres"
	mcpserver "postgres-mcp/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadMCPEnv(); err != nil {
		return err
	}
	transport, err := configuredTransport(os.Getenv("MCP_TRANSPORT"))
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch transport {
	case "stdio":
		databaseURL := os.Getenv("DATABASE_URL")
		if databaseURL == "" {
			return fmt.Errorf("DATABASE_URL is required for stdio transport")
		}
		startupContext, cancelStartup := context.WithTimeout(ctx, 10*time.Second)
		defer cancelStartup()
		database, err := postgres.Open(startupContext, databaseURL)
		if err != nil {
			return err
		}
		defer database.Close()
		server := mcpserver.NewMCPServer(database)
		if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
			return fmt.Errorf("run MCP stdio server: %w", err)
		}
	case "streamable-http":
		resolverURL := os.Getenv("MCP_RESOLVER_URL")
		resolverKey := os.Getenv("MCP_RESOLVER_KEY")
		if strings.TrimSpace(resolverURL) == "" || strings.TrimSpace(resolverKey) == "" {
			return fmt.Errorf("MCP_RESOLVER_URL and MCP_RESOLVER_KEY are required for streamable-http transport")
		}
		address := os.Getenv("MCP_HTTP_ADDR")
		if address == "" {
			address = "127.0.0.1:18081"
		}
		handler, err := mcpserver.NewHTTPHandler(resolverURL, resolverKey, slog.Default())
		if err != nil {
			return err
		}
		slog.Info("PostgreSQL MCP HTTP server starting", "address", address)
		if err := serveHTTP(ctx, address, handler); err != nil {
			return err
		}
	default:
		return fmt.Errorf("MCP_TRANSPORT must be stdio or streamable-http")
	}
	return nil
}

func loadMCPEnv() error {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get MCP working directory: %w", err)
	}
	for _, path := range mcpEnvFiles(workingDirectory) {
		if err := godotenv.Load(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("load MCP .env from %q: %w", path, err)
		}
	}
	return nil
}

func mcpEnvFiles(workingDirectory string) []string {
	files := []string{filepath.Join(workingDirectory, ".env")}
	for directory := workingDirectory; ; directory = filepath.Dir(directory) {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			moduleEnv := filepath.Join(directory, ".env")
			if filepath.Clean(moduleEnv) != filepath.Clean(files[0]) {
				files = append(files, moduleEnv)
			}
			break
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
	}
	return files
}

func configuredTransport(value string) (string, error) {
	switch strings.TrimSpace(value) {
	case "stdio":
		return "stdio", nil
	case "streamable-http":
		return "streamable-http", nil
	case "":
		return "", errors.New("MCP_TRANSPORT is required; set it to stdio or streamable-http")
	default:
		return "", errors.New("MCP_TRANSPORT must be stdio or streamable-http")
	}
}

func serveHTTP(ctx context.Context, address string, handler http.Handler) error {
	server := &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveError := make(chan error, 1)
	go func() {
		serveError <- server.ListenAndServe()
	}()

	select {
	case err := <-serveError:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve MCP HTTP: %w", err)
		}
	case <-ctx.Done():
		shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("shut down MCP HTTP server: %w", err)
		}
		if err := <-serveError; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve MCP HTTP: %w", err)
		}
	}
	return nil
}
