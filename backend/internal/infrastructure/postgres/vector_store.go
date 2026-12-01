package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"

	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/util"
)

const embeddingDimensions = 768

type VectorStore struct {
	database *sql.DB
}

var _ document.VectorStore = (*VectorStore)(nil)

func NewVectorStore(database *sql.DB) *VectorStore {
	return &VectorStore{database: database}
}

func (store *VectorStore) StoreChunks(
	ctx context.Context,
	userID string,
	chunks []document.VectorChunk,
) error {
	if userID == "" {
		return errors.New("vector chunk owner is required")
	}
	if len(chunks) == 0 {
		return nil
	}
	if ragDebugEnabled() {
		fmt.Printf("[RAG DEBUG] vector DB write starting: chunks=%d text_bytes=%d dimensions=%d\n",
			len(chunks), chunkTextBytes(chunks), len(chunks[0].Embedding))
	}
	err := util.Transaction(ctx, store.database, func(tx *sql.Tx) error {
		for _, chunk := range chunks {
			if len(chunk.Embedding) != embeddingDimensions {
				return fmt.Errorf(
					"chunk embedding has %d dimensions, expected %d",
					len(chunk.Embedding),
					embeddingDimensions,
				)
			}
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO document_chunks (
					owner_id, document_name, location, chunk_index, chunk_text, embedding
				)
				VALUES ($1, $2, $3, $4, $5, $6::vector)`,
				userID,
				chunk.DocumentName,
				chunk.Location,
				chunk.Index,
				chunk.Text,
				vectorLiteral(chunk.Embedding),
			); err != nil {
				return fmt.Errorf("insert document vector chunk: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("store document vector chunks: %w", err)
	}
	if ragDebugEnabled() {
		fmt.Printf("[RAG DEBUG] vector DB write complete: chunks=%d\n", len(chunks))
	}
	return nil
}

func (store *VectorStore) SearchChunks(
	ctx context.Context,
	userID string,
	embedding []float32,
	limit int,
) ([]document.VectorChunk, error) {
	if userID == "" {
		return nil, errors.New("vector search owner is required")
	}
	if len(embedding) != embeddingDimensions {
		return nil, fmt.Errorf(
			"query embedding has %d dimensions, expected %d",
			len(embedding),
			embeddingDimensions,
		)
	}
	if limit <= 0 {
		return nil, errors.New("vector search limit must be positive")
	}
	if ragDebugEnabled() {
		fmt.Printf("[RAG DEBUG] vector DB search starting: query_dimensions=%d limit=%d\n",
			len(embedding), limit)
	}

	rows, err := store.database.QueryContext(ctx, `
		SELECT document_name, location, chunk_index, chunk_text,
		       1 - (embedding <=> $2::vector) AS similarity
		FROM document_chunks
		WHERE owner_id = $1
		ORDER BY embedding <=> $2::vector
		LIMIT $3`,
		userID,
		vectorLiteral(embedding),
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query document vector chunks: %w", err)
	}
	defer rows.Close()

	chunks := make([]document.VectorChunk, 0, limit)
	for rows.Next() {
		var chunk document.VectorChunk
		if err := rows.Scan(
			&chunk.DocumentName,
			&chunk.Location,
			&chunk.Index,
			&chunk.Text,
			&chunk.Score,
		); err != nil {
			return nil, fmt.Errorf("scan document vector chunk: %w", err)
		}
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate document vector chunks: %w", err)
	}
	if ragDebugEnabled() {
		fmt.Printf("[RAG DEBUG] vector DB search complete: matches=%d retrieved_text_bytes=%d\n",
			len(chunks), chunkTextBytes(chunks))
	}
	return chunks, nil
}

func chunkTextBytes(chunks []document.VectorChunk) int {
	total := 0
	for _, chunk := range chunks {
		total += len(chunk.Text)
	}
	return total
}

func ragDebugEnabled() bool {
	return os.Getenv("RAG_DEBUG") == "true"
}

func vectorLiteral(embedding []float32) string {
	var builder strings.Builder
	builder.WriteByte('[')
	for index, value := range embedding {
		if index > 0 {
			builder.WriteByte(',')
		}
		fmt.Fprintf(&builder, "%.8g", value)
	}
	builder.WriteByte(']')
	return builder.String()
}
