package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/util"
)

const embeddingDimensions = 768

var lexicalTokenPattern = regexp.MustCompile(`[\p{L}\p{N}]+`)

var lexicalStopWords = map[string]struct{}{
	"a": {}, "an": {}, "and": {}, "are": {}, "can": {}, "do": {}, "does": {},
	"for": {}, "how": {}, "i": {}, "is": {}, "me": {}, "my": {}, "of": {},
	"please": {}, "tell": {}, "the": {}, "to": {}, "what": {}, "when": {},
	"where": {}, "which": {}, "who": {}, "why": {},
}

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
	conversationID string,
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
		replacedDocuments := make(map[string]struct{})
		for _, chunk := range chunks {
			if len(chunk.Embedding) != embeddingDimensions {
				return fmt.Errorf(
					"chunk embedding has %d dimensions, expected %d",
					len(chunk.Embedding),
					embeddingDimensions,
				)
			}
			if _, replaced := replacedDocuments[chunk.DocumentName]; !replaced {
				var err error
				if conversationID == "" {
					_, err = tx.ExecContext(ctx, `
						DELETE FROM document_chunks
						WHERE owner_id = $1
						  AND conversation_id IS NULL
						  AND document_name = $2`,
						userID,
						chunk.DocumentName,
					)
				} else {
					_, err = tx.ExecContext(ctx, `
						DELETE FROM document_chunks
						WHERE owner_id = $1
						  AND conversation_id = $2::uuid
						  AND document_name = $3`,
						userID,
						conversationID,
						chunk.DocumentName,
					)
				}
				if err != nil {
					return fmt.Errorf("replace document vector chunks: %w", err)
				}
				replacedDocuments[chunk.DocumentName] = struct{}{}
			}
			var err error
			if conversationID == "" {
				_, err = tx.ExecContext(ctx, `
				INSERT INTO document_chunks (
					owner_id, conversation_id, document_name, location, chunk_index, chunk_text, embedding
				)
				VALUES ($1, NULL, $2, $3, $4, $5, $6::vector)`,
					userID,
					chunk.DocumentName,
					chunk.Location,
					chunk.Index,
					chunk.Text,
					vectorLiteral(chunk.Embedding),
				)
			} else {
				_, err = tx.ExecContext(ctx, `
				INSERT INTO document_chunks (
					owner_id, conversation_id, document_name, location, chunk_index, chunk_text, embedding
				)
				VALUES ($1, $2::uuid, $3, $4, $5, $6, $7::vector)`,
					userID,
					conversationID,
					chunk.DocumentName,
					chunk.Location,
					chunk.Index,
					chunk.Text,
					vectorLiteral(chunk.Embedding),
				)
			}
			if err != nil {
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

func (store *VectorStore) HasChunks(
	ctx context.Context,
	userID string,
	conversationID string,
) (bool, error) {
	if userID == "" {
		return false, errors.New("vector chunk owner is required")
	}
	var exists bool
	err := store.database.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM document_chunks
			WHERE owner_id = $1
			  AND (($2 = '' AND conversation_id IS NULL)
			       OR conversation_id = NULLIF($2, '')::uuid)
		)`,
		userID,
		conversationID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("check document vector chunks: %w", err)
	}
	return exists, nil
}

func (store *VectorStore) SearchChunks(
	ctx context.Context,
	userID string,
	conversationID string,
	embedding []float32,
	query string,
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

	lexicalQuery := lexicalSearchQuery(query)
	candidateLimit := limit * 4
	rows, err := store.database.QueryContext(ctx, `
		WITH semantic_candidates AS (
			SELECT id, document_name, location, chunk_index, chunk_text, embedding,
			       ROW_NUMBER() OVER (ORDER BY embedding <=> $2::vector) AS rank_position
			FROM document_chunks
			WHERE owner_id = $1
			  AND (($6 = '' AND conversation_id IS NULL)
			       OR conversation_id = NULLIF($6, '')::uuid)
			ORDER BY embedding <=> $2::vector
			LIMIT $4
		),
		keyword_candidates AS (
			SELECT id, document_name, location, chunk_index, chunk_text, embedding,
			       ROW_NUMBER() OVER (
			           ORDER BY ts_rank_cd(
			               to_tsvector('simple', chunk_text),
			               to_tsquery('simple', NULLIF($3, ''))
			           ) DESC
			       ) AS rank_position
			FROM document_chunks
			WHERE owner_id = $1
			  AND (($6 = '' AND conversation_id IS NULL)
			       OR conversation_id = NULLIF($6, '')::uuid)
			  AND to_tsvector('simple', chunk_text)
			      @@ to_tsquery('simple', NULLIF($3, ''))
			ORDER BY ts_rank_cd(
			    to_tsvector('simple', chunk_text),
			    to_tsquery('simple', NULLIF($3, ''))
			) DESC
			LIMIT $4
		),
		ranked_candidates AS (
			SELECT id, document_name, location, chunk_index, chunk_text,
			       1 - (embedding <=> $2::vector) AS similarity,
			       1.0 / (60 + rank_position) AS reciprocal_rank
			FROM semantic_candidates
			UNION ALL
			SELECT id, document_name, location, chunk_index, chunk_text,
			       1 - (embedding <=> $2::vector) AS similarity,
			       1.0 / (60 + rank_position) AS reciprocal_rank
			FROM keyword_candidates
		)
		SELECT document_name, location, chunk_index, chunk_text,
		       MAX(similarity) AS similarity
		FROM ranked_candidates
		GROUP BY id, document_name, location, chunk_index, chunk_text
		ORDER BY SUM(reciprocal_rank) DESC, MAX(similarity) DESC
		LIMIT $5`,
		userID,
		vectorLiteral(embedding),
		lexicalQuery,
		candidateLimit,
		limit,
		conversationID,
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

func lexicalSearchQuery(query string) string {
	tokens := lexicalTokenPattern.FindAllString(strings.ToLower(query), -1)
	terms := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		if _, stopWord := lexicalStopWords[token]; stopWord {
			continue
		}
		if _, duplicate := seen[token]; duplicate {
			continue
		}
		seen[token] = struct{}{}
		terms = append(terms, token)
	}
	return strings.Join(terms, " | ")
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
