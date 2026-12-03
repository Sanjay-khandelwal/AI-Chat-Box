package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	LLMConfig                LLMConfig
	ServerPort               int
	CORSAllowedOrigins       []string
	AuthCookieSecure         bool
	DatabaseURL              string
	PostgresMCPEncryptionKey []byte
	PostgresMCPResolverKey   string
	PostgresMCPServerURL     string
}

var (
	loadOnce sync.Once
	config   Config
	loadErr  error
)

// Load reads the environment configuration once and returns a value copy.
func Load() (Config, error) {
	loadOnce.Do(func() {
		config, loadErr = load()
	})
	return config, loadErr
}

func load() (Config, error) {
	if err := loadEnvFile(); err != nil {
		return Config{}, err
	}

	llmConfig, err := loadLLMConfig()
	if err != nil {
		return Config{}, err
	}

	corsAllowedOrigins, err := loadCORSAllowedOrigins()
	if err != nil {
		return Config{}, err
	}

	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}

	encryptionKey, err := loadPostgresMCPEncryptionKey()
	if err != nil {
		return Config{}, err
	}
	resolverKey := strings.TrimSpace(os.Getenv("POSTGRES_MCP_RESOLVER_KEY"))
	if resolverKey != "" && len(resolverKey) < 32 {
		return Config{}, fmt.Errorf("POSTGRES_MCP_RESOLVER_KEY must contain at least 32 characters")
	}
	mcpServerURL := strings.TrimSpace(os.Getenv("POSTGRES_MCP_SERVER_URL"))
	if len(encryptionKey) > 0 || resolverKey != "" || mcpServerURL != "" {
		if len(encryptionKey) != 32 || resolverKey == "" || mcpServerURL == "" {
			return Config{}, fmt.Errorf("configure POSTGRES_MCP_ENCRYPTION_KEY, POSTGRES_MCP_RESOLVER_KEY, and POSTGRES_MCP_SERVER_URL together")
		}
	}

	port := 8080
	if value := os.Getenv("SERVER_PORT"); value != "" {
		parsedPort, err := strconv.Atoi(value)
		if err != nil || parsedPort < 1 || parsedPort > 65535 {
			return Config{}, fmt.Errorf("SERVER_PORT must be a number from 1 to 65535")
		}
		port = parsedPort
	}

	authCookieSecure := false
	if value := os.Getenv("AUTH_COOKIE_SECURE"); value != "" {
		parsedValue, err := strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf("AUTH_COOKIE_SECURE must be true or false")
		}
		authCookieSecure = parsedValue
	}

	return Config{
		LLMConfig:                llmConfig,
		ServerPort:               port,
		CORSAllowedOrigins:       corsAllowedOrigins,
		AuthCookieSecure:         authCookieSecure,
		DatabaseURL:              databaseURL,
		PostgresMCPEncryptionKey: encryptionKey,
		PostgresMCPResolverKey:   resolverKey,
		PostgresMCPServerURL:     mcpServerURL,
	}, nil
}

func loadPostgresMCPEncryptionKey() ([]byte, error) {
	value := strings.TrimSpace(os.Getenv("POSTGRES_MCP_ENCRYPTION_KEY"))
	if value == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("POSTGRES_MCP_ENCRYPTION_KEY must be a base64-encoded 32-byte key")
	}
	return key, nil
}
