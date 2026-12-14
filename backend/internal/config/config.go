package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	executionconfig "ai-chat-box-code-execution/config"
)

type CodeExecutionConfig = executionconfig.CodeExecutionConfig

type Config struct {
	LLMConfig          LLMConfig
	Whisper            WhisperConfig
	Voice              VoiceConfig
	ImageConfig        ImageConfig
	CodeExecution      CodeExecutionConfig
	ServerPort         int
	CORSAllowedOrigins []string
	AuthCookieSecure   bool
	DatabaseURL        string
	MCPEncryptionKey   []byte
	MCPResolverKey     string
	MCPServerURL       string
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
	if err := executionconfig.LoadEnvFile(); err != nil {
		return Config{}, err
	}

	llmConfig, err := loadLLMConfig()
	if err != nil {
		return Config{}, err
	}
	whisperConfig, err := loadWhisperConfig()
	if err != nil {
		return Config{}, err
	}
	voiceConfig, err := loadVoiceConfig()
	if err != nil {
		return Config{}, err
	}
	imageConfig := loadImageConfig()

	codeExecutionConfig, err := executionconfig.LoadCodeExecution()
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

	encryptionKey, err := loadMCPEncryptionKey()
	if err != nil {
		return Config{}, err
	}
	resolverKey := firstConfiguredValue("MCP_RESOLVER_KEY", "POSTGRES_MCP_RESOLVER_KEY")
	if resolverKey != "" && len(resolverKey) < 32 {
		return Config{}, fmt.Errorf("MCP_RESOLVER_KEY must contain at least 32 characters")
	}
	mcpServerURL := firstConfiguredValue("MCP_SERVER_URL", "POSTGRES_MCP_SERVER_URL")
	if len(encryptionKey) > 0 || resolverKey != "" || mcpServerURL != "" {
		if len(encryptionKey) != 32 || resolverKey == "" || mcpServerURL == "" {
			return Config{}, fmt.Errorf("configure MCP_ENCRYPTION_KEY, MCP_RESOLVER_KEY, and MCP_SERVER_URL together")
		}
	}
	port := 8080
	portValue := strings.TrimSpace(os.Getenv("BACKEND_PORT"))
	if portValue == "" {
		portValue = strings.TrimSpace(os.Getenv("SERVER_PORT"))
	}
	if portValue != "" {
		parsedPort, err := strconv.Atoi(portValue)
		if err != nil || parsedPort < 1 || parsedPort > 65535 {
			return Config{}, fmt.Errorf("BACKEND_PORT or SERVER_PORT must be a number from 1 to 65535")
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
		LLMConfig:          llmConfig,
		Whisper:            whisperConfig,
		Voice:              voiceConfig,
		ImageConfig:        imageConfig,
		CodeExecution:      codeExecutionConfig,
		ServerPort:         port,
		CORSAllowedOrigins: corsAllowedOrigins,
		AuthCookieSecure:   authCookieSecure,
		DatabaseURL:        databaseURL,
		MCPEncryptionKey:   encryptionKey,
		MCPResolverKey:     resolverKey,
		MCPServerURL:       mcpServerURL,
	}, nil
}

func loadMCPEncryptionKey() ([]byte, error) {
	value := firstConfiguredValue("MCP_ENCRYPTION_KEY", "POSTGRES_MCP_ENCRYPTION_KEY")
	if value == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("MCP_ENCRYPTION_KEY must be a base64-encoded 32-byte key")
	}
	return key, nil
}

func firstConfiguredValue(names ...string) string {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
	}
	return ""
}
