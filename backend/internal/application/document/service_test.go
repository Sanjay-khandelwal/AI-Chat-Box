package document

import (
	"context"
	"errors"
	"strings"
	"testing"

	domain "ai-chat-box/internal/domain/document"
)

type extractorStub struct {
	excerpts []domain.Excerpt
	err      error
}

func (stub extractorStub) Extract(context.Context, domain.Upload) ([]domain.Excerpt, error) {
	return stub.excerpts, stub.err
}

func TestProcessAssignsStableSourceIDsAndSafeNames(t *testing.T) {
	service := NewService(extractorStub{excerpts: []domain.Excerpt{
		{Location: "page 1", Text: " First source "},
		{Location: "page 2", Text: "Second source"},
	}})

	sources, err := service.Process(context.Background(), []domain.Upload{
		{Name: `..\private\spec.pdf`, Content: []byte("content")},
	})
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(sources))
	}
	if sources[0].ID != "D1" || sources[1].ID != "D2" {
		t.Errorf("source IDs = %q, %q, want D1 and D2", sources[0].ID, sources[1].ID)
	}
	if sources[0].Name != "spec.pdf" || sources[0].Text != "First source" {
		t.Errorf("first source = %#v", sources[0])
	}
}

func TestProcessEnforcesDocumentAndContextLimits(t *testing.T) {
	t.Run("too many documents", func(t *testing.T) {
		service := NewService(extractorStub{})
		uploads := make([]domain.Upload, maxDocuments+1)
		_, err := service.Process(context.Background(), uploads)
		if !errors.Is(err, domain.ErrTooManyDocuments) {
			t.Fatalf("Process() error = %v, want ErrTooManyDocuments", err)
		}
	})

	t.Run("context too large", func(t *testing.T) {
		service := NewService(extractorStub{excerpts: []domain.Excerpt{
			{Text: strings.Repeat("x", maxContextCharacters+1)},
		}})
		_, err := service.Process(context.Background(), []domain.Upload{{Name: "large.txt"}})
		if !errors.Is(err, domain.ErrContextTooLarge) {
			t.Fatalf("Process() error = %v, want ErrContextTooLarge", err)
		}
	})
}
