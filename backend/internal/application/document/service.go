package document

import (
	"context"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	domain "ai-chat-box/internal/domain/document"
)

const (
	maxDocuments          = 4
	maxDocumentBytes      = 8 << 20
	maxContextCharacters  = 120_000
	maxContextSourceCount = 100
)

type Service interface {
	Process(context.Context, []domain.Upload) ([]domain.Source, error)
}

type service struct {
	extractor domain.Extractor
}

var _ Service = (*service)(nil)

func NewService(extractor domain.Extractor) Service {
	return &service{extractor: extractor}
}

func (service *service) Process(ctx context.Context, uploads []domain.Upload) ([]domain.Source, error) {
	if len(uploads) > maxDocuments {
		return nil, domain.ErrTooManyDocuments
	}

	var sources []domain.Source
	totalCharacters := 0

	for _, upload := range uploads {
		if len(upload.Content) > maxDocumentBytes {
			return nil, fmt.Errorf("%w: %s", domain.ErrDocumentTooLarge, safeName(upload.Name))
		}

		excerpts, err := service.extractor.Extract(ctx, upload)
		if err != nil {
			return nil, fmt.Errorf("extract %s: %w", safeName(upload.Name), err)
		}
		if len(excerpts)+len(sources) > maxContextSourceCount {
			return nil, domain.ErrContextTooLarge
		}

		for _, excerpt := range excerpts {
			text := strings.TrimSpace(excerpt.Text)
			if text == "" {
				continue
			}
			totalCharacters += utf8.RuneCountInString(text)
			if totalCharacters > maxContextCharacters {
				return nil, domain.ErrContextTooLarge
			}
			sources = append(sources, domain.Source{
				ID:       fmt.Sprintf("D%d", len(sources)+1),
				Name:     safeName(upload.Name),
				Location: excerpt.Location,
				Text:     text,
			})
		}
	}

	if len(uploads) > 0 && len(sources) == 0 {
		return nil, domain.ErrNoText
	}
	return sources, nil
}

func safeName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = path.Base(name)
	if name == "." || name == "/" || strings.TrimSpace(name) == "" {
		return "document"
	}
	return name
}
