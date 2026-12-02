package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"postgres-mcp/internal/postgres"
	"postgres-mcp/internal/tools"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	startupContext, cancelStartup := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStartup()

	database, err := postgres.Open(startupContext, databaseURL)
	if err != nil {
		return err
	}
	defer database.Close()

	server := mcp.NewServer(&mcp.Implementation{
		Name:        "postgres-mcp",
		Title:       "PostgreSQL MCP Server",
		Description: "Read-only PostgreSQL schema and query tools",
		Version:     "1.0.0",
	}, nil)
	tools.NewPostgresTools(database).Register(server)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil {
		return fmt.Errorf("run MCP server: %w", err)
	}
	return nil
}
