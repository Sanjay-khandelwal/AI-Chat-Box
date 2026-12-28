package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultWhisperServerURL = "http://127.0.0.1:8081"
	defaultWhisperTimeout   = 3 * time.Minute
)

type WhisperConfig struct {
	ServerURL string
	Timeout   time.Duration
}

func loadWhisperConfig() (WhisperConfig, error) {
	serverURL := strings.TrimSpace(os.Getenv("WHISPER_URL"))
	if serverURL == "" {
		serverURL = strings.TrimSpace(os.Getenv("WHISPER_SERVER_URL"))
	}
	if serverURL == "" {
		serverURL = defaultWhisperServerURL
	}
	parsedURL, err := url.Parse(serverURL)
	if err != nil ||
		(parsedURL.Scheme != "http" && parsedURL.Scheme != "https") ||
		parsedURL.Host == "" ||
		parsedURL.User != nil ||
		parsedURL.RawQuery != "" ||
		parsedURL.Fragment != "" {
		return WhisperConfig{}, fmt.Errorf("WHISPER_URL or WHISPER_SERVER_URL must be an HTTP(S) URL without credentials or query parameters")
	}

	timeout := defaultWhisperTimeout
	if value := strings.TrimSpace(os.Getenv("WHISPER_TIMEOUT_SECONDS")); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil || seconds < 1 || seconds > 600 {
			return WhisperConfig{}, fmt.Errorf("WHISPER_TIMEOUT_SECONDS must be a number from 1 to 600")
		}
		timeout = time.Duration(seconds) * time.Second
	}

	return WhisperConfig{ServerURL: strings.TrimRight(serverURL, "/"), Timeout: timeout}, nil
}
