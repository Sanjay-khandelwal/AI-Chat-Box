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
