package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

const defaultLLMTimeout = 30 * time.Second

const defaultSystemPrompt = ``

type LLMConfig struct {
	GeminiAPIKey         string
	GeminiModel          string
	GeminiEmbeddingModel string
	SystemPrompt         string
	Timeout              time.Duration
}

func loadLLMConfig() (LLMConfig, error) {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		return LLMConfig{}, errors.New("GEMINI_API_KEY is required")
	}

	model := os.Getenv("GEMINI_MODEL")
	if model == "" {
		return LLMConfig{}, errors.New("GEMINI_MODEL is required")
	}
	embeddingModel := os.Getenv("GEMINI_EMBEDDING_MODEL")
	if embeddingModel == "" {
		embeddingModel = "gemini-embedding-001"
	}

	timeout := defaultLLMTimeout
	if value := os.Getenv("LLM_TIMEOUT_SECONDS"); value != "" {
		seconds, err := strconv.Atoi(value)
		if err != nil || seconds < 1 || seconds > 300 {
			return LLMConfig{}, fmt.Errorf("LLM_TIMEOUT_SECONDS must be a number from 1 to 300")
		}
		timeout = time.Duration(seconds) * time.Second
	}

	return LLMConfig{
		GeminiAPIKey:         apiKey,
		GeminiModel:          model,
		GeminiEmbeddingModel: embeddingModel,
		SystemPrompt:         defaultSystemPrompt,
		Timeout:              timeout,
	}, nil
}
