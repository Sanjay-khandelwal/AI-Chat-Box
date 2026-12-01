package rag

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	applicationusage "ai-chat-box/internal/application/usage"
	"ai-chat-box/internal/domain/document"
	usagedomain "ai-chat-box/internal/domain/usage"
)

const (
	maxDocuments           = 4
	maxDocumentBytes       = 8 << 20
	maxChunkCharacters     = 600
	chunkOverlapCharacters = 80
	maxRetrievedChunks     = 3
	maxContextCharacters   = 1_800
)

type Service interface {
	Process(context.Context, string, string, []document.Upload) ([]document.Source, error)
}

type embedder interface {
	EmbedQuery(context.Context, string) ([]float32, error)
	EmbedBatch(context.Context, []string) ([][]float32, error)
	CountEmbeddingTokens(context.Context, []string) (int64, error)
}

type chunk struct {
	name     string
	location string
	text     string
	vector   []float32
	score    float64
}

type vectorStore interface {
	StoreChunks(context.Context, string, []document.VectorChunk) error
	SearchChunks(context.Context, string, []float32, string, int) ([]document.VectorChunk, error)
}

type service struct {
	embedder  embedder
	extractor document.Extractor
	store     vectorStore
	usage     applicationusage.Service
}

var _ Service = (*service)(nil)

func NewService(
	embedder embedder,
	extractor document.Extractor,
	store vectorStore,
	usageService applicationusage.Service,
) Service {
	return &service{
		embedder:  embedder,
		extractor: extractor,
		store:     store,
		usage:     usageService,
	}
}

func (service *service) Process(
	ctx context.Context,
	userID string,
	query string,
	uploads []document.Upload,
) ([]document.Source, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(uploads) == 0 && userID == "" {
		return nil, nil
	}
	if len(uploads) > maxDocuments {
		return nil, document.ErrTooManyDocuments
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("RAG query cannot be empty")
	}

	var chunks []chunk
	for _, upload := range uploads {
		name := safeName(upload.Name)
		if len(upload.Content) > maxDocumentBytes {
			return nil, fmt.Errorf("%w: %s", document.ErrDocumentTooLarge, name)
		}
		excerpts, err := service.extractor.Extract(ctx, upload)
		if err != nil {
			return nil, fmt.Errorf("extract %s: %w", name, err)
		}
		for _, excerpt := range excerpts {
			for _, text := range splitChunks(excerpt.Text) {
				chunks = append(chunks, chunk{
					name:     name,
					location: excerpt.Location,
					text:     text,
				})
			}
		}
	}
	if len(uploads) > 0 && len(chunks) == 0 {
		return nil, document.ErrNoText
	}

	if len(chunks) > 0 {
		texts := make([]string, len(chunks))
		for index := range chunks {
			texts[index] = chunks[index].text
		}
		reservation, inputTokens, err := service.reserveEmbedding(ctx, userID, texts)
		if err != nil {
			return nil, err
		}
		if ragDebugEnabled() {
			fmt.Println("[RAG DEBUG] document text before embedding:", texts)
		}
		vectors, err := service.embedder.EmbedBatch(ctx, texts)
		if err != nil {
			if reservation.ID != "" {
				if releaseErr := service.usage.Release(ctx, reservation); releaseErr != nil {
					return nil, errors.Join(fmt.Errorf("embed document chunks: %w", err), releaseErr)
				}
			}
			return nil, fmt.Errorf("embed document chunks: %w", err)
		}
		if err := service.settleEmbedding(ctx, reservation, inputTokens); err != nil {
			return nil, err
		}
		if len(vectors) != len(chunks) {
			return nil, fmt.Errorf("embedder returned %d vectors for %d chunks", len(vectors), len(chunks))
		}
		if ragDebugEnabled() {
			fmt.Println("[RAG DEBUG] document vectors after embedding:", vectors)
		}
		for index := range chunks {
			chunks[index].vector = vectors[index]
		}
	}

	if userID != "" && service.store == nil {
		return nil, errors.New("RAG vector store is not configured")
	}
	if userID != "" && len(chunks) > 0 {
		storedChunks := make([]document.VectorChunk, 0, len(chunks))
		for index, current := range chunks {
			storedChunks = append(storedChunks, document.VectorChunk{
				DocumentName: current.name,
				Location:     current.location,
				Index:        index,
				Text:         current.text,
				Embedding:    current.vector,
			})
		}
		if err := service.store.StoreChunks(ctx, userID, storedChunks); err != nil {
			return nil, fmt.Errorf("store document vectors: %w", err)
		}
	}

	if ragDebugEnabled() {
		fmt.Println("[RAG DEBUG] query before embedding:", query)
	}
	queryReservation, queryTokens, err := service.reserveEmbedding(ctx, userID, []string{query})
	if err != nil {
		return nil, err
	}
	queryVector, err := service.embedder.EmbedQuery(ctx, query)
	if err != nil {
		if queryReservation.ID != "" {
			if releaseErr := service.usage.Release(ctx, queryReservation); releaseErr != nil {
				return nil, errors.Join(fmt.Errorf("embed RAG query: %w", err), releaseErr)
			}
		}
		return nil, fmt.Errorf("embed RAG query: %w", err)
	}
	if err := service.settleEmbedding(ctx, queryReservation, queryTokens); err != nil {
		return nil, err
	}
	if ragDebugEnabled() {
		fmt.Println("[RAG DEBUG] query vector after embedding:", queryVector)
	}

	if userID != "" {
		retrieved, err := service.store.SearchChunks(
			ctx,
			userID,
			queryVector,
			query,
			maxRetrievedChunks,
		)
		if err != nil {
			return nil, fmt.Errorf("search stored document vectors: %w", err)
		}
		return sourcesFromStoredChunks(retrieved), nil
	}

	for index := range chunks {
		chunks[index].score = cosineSimilarity(queryVector, chunks[index].vector)
	}
	sort.SliceStable(chunks, func(left, right int) bool {
		return chunks[left].score > chunks[right].score
	})

	sources := make([]document.Source, 0, maxRetrievedChunks)
	totalCharacters := 0
	for index, retrieved := range chunks {
		if index >= maxRetrievedChunks {
			break
		}
		characters := utf8.RuneCountInString(retrieved.text)
		if totalCharacters+characters > maxContextCharacters {
			continue
		}
		totalCharacters += characters
		if ragDebugEnabled() {
			fmt.Printf("[RAG DEBUG] selected context %d (cosine similarity %.4f): %s\n",
				len(sources)+1, retrieved.score, retrieved.text)
		}
		sources = append(sources, document.Source{
			ID:       fmt.Sprintf("D%d", len(sources)+1),
			Name:     retrieved.name,
			Location: retrieved.location,
			Text:     retrieved.text,
		})
	}
	if len(sources) == 0 {
		return nil, document.ErrContextTooLarge
	}
	return sources, nil
}

func (service *service) reserveEmbedding(
	ctx context.Context,
	userID string,
	texts []string,
) (usagedomain.Reservation, int64, error) {
	if userID == "" || service.usage == nil {
		return usagedomain.Reservation{}, 0, nil
	}
	tokens, err := service.embedder.CountEmbeddingTokens(ctx, texts)
	if err != nil {
		return usagedomain.Reservation{}, 0, fmt.Errorf("count embedding tokens: %w", err)
	}
	reservation, err := service.usage.Reserve(ctx, userID, tokens, 0)
	if err != nil {
		return usagedomain.Reservation{}, 0, err
	}
	return reservation, tokens, nil
}

func (service *service) settleEmbedding(
	ctx context.Context,
	reservation usagedomain.Reservation,
	tokens int64,
) error {
	if reservation.ID == "" {
		return nil
	}
	if err := service.usage.Settle(ctx, reservation, tokens, 0, "gemini-embedding"); err != nil {
		if releaseErr := service.usage.Release(ctx, reservation); releaseErr != nil {
			return errors.Join(fmt.Errorf("record embedding usage: %w", err), releaseErr)
		}
		return fmt.Errorf("record embedding usage: %w", err)
	}
	return nil
}

func sourcesFromStoredChunks(chunks []document.VectorChunk) []document.Source {
	sources := make([]document.Source, 0, len(chunks))
	totalCharacters := 0
	for _, retrieved := range chunks {
		if len(sources) == maxRetrievedChunks {
			break
		}
		characters := utf8.RuneCountInString(retrieved.Text)
		if totalCharacters+characters > maxContextCharacters {
			continue
		}
		totalCharacters += characters
		if ragDebugEnabled() {
			fmt.Printf("[RAG DEBUG] selected context %d (cosine similarity %.4f): %s\n",
				len(sources)+1, retrieved.Score, retrieved.Text)
		}
		sources = append(sources, document.Source{
			ID:       fmt.Sprintf("D%d", len(sources)+1),
			Name:     retrieved.DocumentName,
			Location: retrieved.Location,
			Text:     retrieved.Text,
		})
	}
	return sources
}

func ragDebugEnabled() bool {
	return os.Getenv("RAG_DEBUG") == "true"
}

func splitChunks(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}

	runes := []rune(text)
	if len(runes) <= maxChunkCharacters {
		return []string{text}
	}

	chunks := make([]string, 0, (len(runes)/maxChunkCharacters)+1)
	for start := 0; start < len(runes); {
		end := start + maxChunkCharacters
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[start:end])))

		if end == len(runes) {
			break
		}
		next := end - chunkOverlapCharacters
		if next <= start {
			next = end
		}
		start = next
	}
	return chunks
}

func cosineSimilarity(left, right []float32) float64 {
	if len(left) == 0 || len(left) != len(right) {
		return -1
	}
	var dot, leftMagnitude, rightMagnitude float64
	for index := range left {
		dot += float64(left[index]) * float64(right[index])
		leftMagnitude += float64(left[index]) * float64(left[index])
		rightMagnitude += float64(right[index]) * float64(right[index])
	}
	if leftMagnitude == 0 || rightMagnitude == 0 {
		return -1
	}
	return dot / (math.Sqrt(leftMagnitude) * math.Sqrt(rightMagnitude))
}

func safeName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = path.Base(name)
	if name == "." || name == "/" || strings.TrimSpace(name) == "" {
		return "document"
	}
	return name
}
