package config

import (
	"testing"
	"time"
)

func TestLoadLLMConfig(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	t.Setenv("GEMINI_MODEL", "test-model")
	t.Setenv("LLM_SYSTEM_PROMPT", "This value must not override the built-in prompt.")
	t.Setenv("LLM_TIMEOUT_SECONDS", "45")

	config, err := loadLLMConfig()
	if err != nil {
		t.Fatalf("loadLLMConfig() error = %v", err)
	}
	if config.GeminiAPIKey != "test-key" || config.GeminiModel != "test-model" {
		t.Errorf("Gemini config = %#v", config)
	}
	if config.SystemPrompt != defaultSystemPrompt {
		t.Error("SystemPrompt did not use the built-in prompt")
	}
	if config.Timeout != 45*time.Second {
		t.Errorf("Timeout = %s, want %s", config.Timeout, 45*time.Second)
	}
}

func TestLoadLLMConfigDefaultsTimeout(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	t.Setenv("GEMINI_MODEL", "test-model")
	t.Setenv("LLM_TIMEOUT_SECONDS", "")

	config, err := loadLLMConfig()
	if err != nil {
		t.Fatalf("loadLLMConfig() error = %v", err)
	}
	if config.Timeout != defaultLLMTimeout {
		t.Errorf("Timeout = %s, want %s", config.Timeout, defaultLLMTimeout)
	}
}

func TestLoadLLMConfigRejectsInvalidTimeout(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	t.Setenv("GEMINI_MODEL", "test-model")
	t.Setenv("LLM_TIMEOUT_SECONDS", "0")

	if _, err := loadLLMConfig(); err == nil {
		t.Fatal("loadLLMConfig() error = nil, want timeout validation error")
	}
}
