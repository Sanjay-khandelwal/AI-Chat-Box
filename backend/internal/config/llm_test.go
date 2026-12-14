package config

import (
	"strings"
	"testing"
)

func TestLoadLLMConfigUsesImprovedDefaultSystemPrompt(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-api-key")
	t.Setenv("GEMINI_MODEL", "test-model")
	t.Setenv("GEMINI_EMBEDDING_MODEL", "")
	t.Setenv("LLM_TIMEOUT_SECONDS", "")

	configuration, err := loadLLMConfig()
	if err != nil {
		t.Fatalf("loadLLMConfig returned error: %v", err)
	}

	for _, expected := range []string{
		"human-friendly language",
		"full relevant information",
		`section titled "Solution steps"`,
		"Do not invent facts or sources",
		"latest user message",
		"Never switch languages",
	} {
		if !strings.Contains(configuration.SystemPrompt, expected) {
			t.Errorf("SystemPrompt does not contain %q", expected)
		}
	}
}
