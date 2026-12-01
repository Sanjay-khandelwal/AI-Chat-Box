package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	LLMConfig          LLMConfig
	ServerPort         int
	CORSAllowedOrigins []string
	AuthCookieSecure   bool
	DatabaseURL        string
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
		LLMConfig:          llmConfig,
		ServerPort:         port,
		CORSAllowedOrigins: corsAllowedOrigins,
		AuthCookieSecure:   authCookieSecure,
		DatabaseURL:        databaseURL,
	}, nil
}
