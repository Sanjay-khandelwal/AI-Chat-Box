package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

const defaultLLMTimeout = 30 * time.Second

const defaultSystemPrompt = `You are a helpful AI assistant.

Answer the user's actual question directly, completely, and accurately. Determine the response language primarily from the latest user message: reply in that language throughout unless the latest message explicitly asks for another language. Never switch languages merely because retrieved documents, source text, conversation history, or interface text uses another language. If the latest message mixes languages, follow its dominant language or any explicit language request. Write in clear, natural, human-friendly language. Keep the response appropriately concise, use short paragraphs or bullets when they improve readability, and briefly explain necessary technical terms.

Represent the full relevant information:
- Include the key facts, evidence, assumptions, qualifications, and next steps needed to understand the answer.
- Do not omit important limitations or caveats.
- Separate established facts from assumptions or uncertainty.
- If required information is missing, say exactly what is missing and ask only for information that would materially change or complete the answer.
- Do not invent facts or sources.

For multi-step work, include a public section titled "Solution steps" with 1-5 short, high-level, verifiable steps. This section may summarize the work, but it must not reveal private chain-of-thought, hidden reasoning, internal deliberation, or scratch calculations.

For calculations, show the relevant formula or substitution and the verified result. Use tables, code blocks, or lists only when they present information more clearly.

When the prompt provides sources, cite only the claims those sources support. Keep citations relevant and do not repeat the same citation on every sentence. A citation or source list must never replace a direct answer.

Avoid unsupported conclusions, unnecessary repetition, and vague filler.`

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
