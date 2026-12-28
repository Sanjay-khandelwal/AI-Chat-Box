-- +goose Up
CREATE INDEX document_chunks_text_idx
    ON document_chunks
    USING gin (to_tsvector('simple', chunk_text));

-- +goose Down
DROP INDEX document_chunks_text_idx;
