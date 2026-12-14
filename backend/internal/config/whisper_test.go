package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadWhisperConfigUsesComposeHostDefaults(t *testing.T) {
	t.Setenv("WHISPER_URL", "")
	t.Setenv("WHISPER_SERVER_URL", "")
	t.Setenv("WHISPER_TIMEOUT_SECONDS", "")

	configuration, err := loadWhisperConfig()
	if err != nil {
		t.Fatalf("loadWhisperConfig() error = %v", err)
	}
	if configuration.ServerURL != defaultWhisperServerURL {
		t.Errorf("ServerURL = %q, want %q", configuration.ServerURL, defaultWhisperServerURL)
	}
	if configuration.Timeout != defaultWhisperTimeout {
		t.Errorf("Timeout = %s, want %s", configuration.Timeout, defaultWhisperTimeout)
	}
}

func TestLoadWhisperConfigValidatesURLAndTimeout(t *testing.T) {
	tests := []struct {
		name        string
		serverURL   string
		timeout     string
		wantTimeout time.Duration
		wantError   string
	}{
		{
			name:        "valid configuration",
			serverURL:   "http://whisper:8080/",
			timeout:     "90",
			wantTimeout: 90 * time.Second,
		},
		{
			name:      "invalid server URL",
			serverURL: "file:///tmp/whisper",
			wantError: "WHISPER_SERVER_URL",
		},
		{
			name:      "invalid timeout",
			serverURL: "http://whisper:8080",
			timeout:   "601",
			wantError: "WHISPER_TIMEOUT_SECONDS",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("WHISPER_URL", "")
			t.Setenv("WHISPER_SERVER_URL", test.serverURL)
			t.Setenv("WHISPER_TIMEOUT_SECONDS", test.timeout)

			configuration, err := loadWhisperConfig()
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("loadWhisperConfig() error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatalf("loadWhisperConfig() error = %v", err)
			}
			if configuration.ServerURL != "http://whisper:8080" {
				t.Errorf("ServerURL = %q, want http://whisper:8080", configuration.ServerURL)
			}
			if configuration.Timeout != test.wantTimeout {
				t.Errorf("Timeout = %s, want %s", configuration.Timeout, test.wantTimeout)
			}
		})
	}
}

func TestLoadWhisperConfigAcceptsWHISPERURL(t *testing.T) {
	t.Setenv("WHISPER_URL", "http://whisper:8080")
	t.Setenv("WHISPER_SERVER_URL", "http://legacy-whisper:8080")
	t.Setenv("WHISPER_TIMEOUT_SECONDS", "")

	configuration, err := loadWhisperConfig()
	if err != nil {
		t.Fatalf("loadWhisperConfig() error = %v", err)
	}
	if configuration.ServerURL != "http://whisper:8080" {
		t.Errorf("ServerURL = %q, want WHISPER_URL value", configuration.ServerURL)
	}
}
