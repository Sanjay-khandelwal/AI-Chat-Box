package llm

import "context"

type Responder interface {
	Respond(context.Context, Prompt) (Response, error)
}

type Streamer interface {
	Stream(context.Context, Prompt, func(string) error) (Response, error)
}

type Embedder interface {
	Embed(context.Context, string) ([]float32, error)
	EmbedQuery(context.Context, string) ([]float32, error)
	EmbedBatch(context.Context, []string) ([][]float32, error)
}

type TokenCounter interface {
	CountPromptTokens(context.Context, Prompt) (int64, error)
	CountEmbeddingTokens(context.Context, []string) (int64, error)
	CountOutputTokens(context.Context, string) (int64, error)
}
