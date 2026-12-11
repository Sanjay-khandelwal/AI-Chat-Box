package document

import (
	"context"
	"errors"
)

var (
	ErrUnsupportedDocument = errors.New("unsupported document type")
	ErrInvalidDocument     = errors.New("invalid or unreadable document")
	ErrNoText              = errors.New("document contains no extractable text")
	ErrTooManyDocuments    = errors.New("too many documents")
	ErrDocumentTooLarge    = errors.New("document exceeds the size limit")
	ErrContextTooLarge     = errors.New("combined document context exceeds the size limit")
)

type Upload struct {
	Name    string
	Content []byte
}

type Excerpt struct {
	Location string
	Text     string
}

type Source struct {
	ID       string
	Name     string
	Location string
	Text     string
}

type Extractor interface {
	Extract(context.Context, Upload) ([]Excerpt, error)
}

type VectorChunk struct {
	DocumentName string
	Location     string
	Index        int
	Text         string
	Embedding    []float32
	Score        float64
}

type VectorStore interface {
	StoreChunks(context.Context, string, string, []VectorChunk) error
	HasChunks(context.Context, string, string) (bool, error)
	SearchChunks(context.Context, string, string, []float32, string, int) ([]VectorChunk, error)
}
