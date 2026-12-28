package rag

import (
	"context"
	"sort"
	"strings"
	"testing"

	"ai-chat-box/internal/domain/document"
)

type fakeEmbedder struct{}

func (fakeEmbedder) EmbedQuery(context.Context, string) ([]float32, error) {
	return []float32{1, 0}, nil
}

type countingEmbedder struct {
	queryCalls int
	batchCalls int
}

func (embedder *countingEmbedder) EmbedQuery(context.Context, string) ([]float32, error) {
	embedder.queryCalls++
	return []float32{1, 0}, nil
}

func (embedder *countingEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	embedder.batchCalls++
	vectors := make([][]float32, len(texts))
	for index := range vectors {
		vectors[index] = []float32{1, 0}
	}
	return vectors, nil
}

func (fakeEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for index, text := range texts {
		if text == "authentication details" {
			vectors[index] = []float32{1, 0}
		} else {
			vectors[index] = []float32{0, 1}
		}
	}
	return vectors, nil
}

type fakeExtractor struct{}

func (fakeExtractor) Extract(context.Context, document.Upload) ([]document.Excerpt, error) {
	return []document.Excerpt{{
		Location: "page 1",
		Text:     "authentication details",
	}}, nil
}

type fakeVectorStore struct {
	chunksByConversation map[string][]document.VectorChunk
}

func (store *fakeVectorStore) StoreChunks(
	_ context.Context,
	owner string,
	conversation string,
	chunks []document.VectorChunk,
) error {
	if store.chunksByConversation == nil {
		store.chunksByConversation = make(map[string][]document.VectorChunk)
	}
	key := owner + "/" + conversation
	store.chunksByConversation[key] = append(store.chunksByConversation[key], chunks...)
	return nil
}

func (store *fakeVectorStore) HasChunks(
	_ context.Context,
	owner string,
	conversation string,
) (bool, error) {
	return len(store.chunksByConversation[owner+"/"+conversation]) > 0, nil
}

func (store *fakeVectorStore) SearchChunks(
	_ context.Context,
	owner string,
	conversation string,
	query []float32,
	_ string,
	limit int,
) ([]document.VectorChunk, error) {
	chunks := append([]document.VectorChunk(nil), store.chunksByConversation[owner+"/"+conversation]...)
	for index := range chunks {
		chunks[index].Score = cosineSimilarity(query, chunks[index].Embedding)
	}
	sort.SliceStable(chunks, func(left, right int) bool {
		return chunks[left].Score > chunks[right].Score
	})
	if len(chunks) > limit {
		chunks = chunks[:limit]
	}
	return chunks, nil
}

func TestProcessRetrievesRelevantChunk(t *testing.T) {
	service := NewService(fakeEmbedder{}, fakeExtractor{}, nil)

	sources, err := service.Process(
		context.Background(),
		"",
		"",
		"How does authentication work?",
		[]document.Upload{{Name: "guide.txt", Content: []byte("test")}},
	)
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(sources) != 1 {
		t.Fatalf("expected one source, got %d", len(sources))
	}
	if sources[0].Name != "guide.txt" ||
		sources[0].Location != "page 1" ||
		sources[0].Text != "authentication details" {
		t.Fatalf("unexpected source: %+v", sources[0])
	}
}

func TestProcessRetrievesPriorOwnerDocumentsWithoutUploads(t *testing.T) {
	store := &fakeVectorStore{}
	service := NewService(fakeEmbedder{}, fakeExtractor{}, store)
	ctx := context.Background()

	_, err := service.Process(
		ctx,
		"user-1",
		"conversation-1",
		"How does authentication work?",
		[]document.Upload{{Name: "guide.txt", Content: []byte("test")}},
	)
	if err != nil {
		t.Fatalf("Process upload returned error: %v", err)
	}

	sources, err := service.Process(ctx, "user-1", "conversation-1", "How does authentication work?", nil)
	if err != nil {
		t.Fatalf("Process retrieval returned error: %v", err)
	}
	if len(sources) != 1 || sources[0].Name != "guide.txt" {
		t.Fatalf("expected the previously uploaded document, got %+v", sources)
	}

	otherOwnerSources, err := service.Process(
		ctx,
		"user-2",
		"conversation-2",
		"How does authentication work?",
		nil,
	)
	if err != nil {
		t.Fatalf("Process for another owner returned error: %v", err)
	}
	if len(otherOwnerSources) != 0 {
		t.Fatalf("expected no cross-owner documents, got %+v", otherOwnerSources)
	}

	otherConversationSources, err := service.Process(
		ctx,
		"user-1",
		"conversation-2",
		"How does authentication work?",
		nil,
	)
	if err != nil {
		t.Fatalf("Process for another conversation returned error: %v", err)
	}
	if len(otherConversationSources) != 0 {
		t.Fatalf("expected no cross-conversation documents, got %+v", otherConversationSources)
	}
}

func TestProcessSkipsEmbeddingWithoutConversationDocuments(t *testing.T) {
	embedder := &countingEmbedder{}
	store := &fakeVectorStore{}
	service := NewService(embedder, fakeExtractor{}, store)

	sources, err := service.Process(
		context.Background(),
		"user-1",
		"conversation-without-documents",
		"How does authentication work?",
		nil,
	)
	if err != nil {
		t.Fatalf("Process returned error: %v", err)
	}
	if len(sources) != 0 {
		t.Fatalf("sources = %+v, want none", sources)
	}
	if embedder.queryCalls != 0 || embedder.batchCalls != 0 {
		t.Fatalf("embedding calls = query:%d batch:%d, want none", embedder.queryCalls, embedder.batchCalls)
	}
}

func TestSplitChunksUsesSmallOverlappingChunks(t *testing.T) {
	text := strings.Repeat("a", 2_200)
	chunks := splitChunks(text)
	if len(chunks) != 5 {
		t.Fatalf("expected 5 chunks, got %d", len(chunks))
	}
	for index, current := range chunks {
		if len([]rune(current)) > maxChunkCharacters {
			t.Errorf("chunk %d exceeds %d characters", index, maxChunkCharacters)
		}
	}
	if !strings.HasSuffix(chunks[0], strings.Repeat("a", chunkOverlapCharacters)) ||
		!strings.HasPrefix(chunks[1], strings.Repeat("a", chunkOverlapCharacters)) {
		t.Fatal("expected adjacent chunks to overlap")
	}
}
