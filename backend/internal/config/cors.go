package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

var defaultCORSOrigins = []string{
	"http://localhost:5173",
	"http://127.0.0.1:5173",
	"http://localhost:3000",
	"http://127.0.0.1:3000",
}

func loadCORSAllowedOrigins() ([]string, error) {
	value := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS"))
	var origins []string
	if value == "" {
		origins = append(origins, defaultCORSOrigins...)
	} else {
		origins = strings.Split(value, ",")
	}

	if frontendURL := strings.TrimSpace(os.Getenv("FRONTEND_URL")); frontendURL != "" {
		origins = append(origins, frontendURL)
	}

	normalizedOrigins := make([]string, 0, len(origins))
	seenOrigins := make(map[string]struct{}, len(origins))
	for _, origin := range origins {
		normalizedOrigin, err := normalizeCORSOrigin(strings.TrimSpace(origin))
		if err != nil {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGINS contains an invalid origin")
		}
		if _, exists := seenOrigins[normalizedOrigin]; exists {
			continue
		}
		seenOrigins[normalizedOrigin] = struct{}{}
		normalizedOrigins = append(normalizedOrigins, normalizedOrigin)
	}

	return normalizedOrigins, nil
}

func normalizeCORSOrigin(origin string) (string, error) {
	if origin == "" || strings.Contains(origin, "*") {
		return "", fmt.Errorf("origin must not be empty or wildcard")
	}

	parsedOrigin, err := url.Parse(origin)
	if err != nil {
		return "", fmt.Errorf("parse origin: %w", err)
	}

	if (parsedOrigin.Scheme != "http" && parsedOrigin.Scheme != "https") ||
		parsedOrigin.Host == "" ||
		parsedOrigin.User != nil ||
		(parsedOrigin.Path != "" && parsedOrigin.Path != "/") ||
		parsedOrigin.RawQuery != "" ||
		parsedOrigin.Fragment != "" {
		return "", fmt.Errorf("origin must contain only a scheme and host")
	}

	return strings.ToLower(parsedOrigin.Scheme + "://" + parsedOrigin.Host), nil
}
