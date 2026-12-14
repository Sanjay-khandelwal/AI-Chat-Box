package chat

import (
	"strings"
	"testing"

	"ai-chat-box/internal/domain/llm"
)

func TestAddDocumentContextRequestsNaturalAnswersAndFocusedCitations(t *testing.T) {
	prompt := addDocumentContext("Explain this simply.", []llm.Source{
		{ID: "D1", Name: "guide.pdf", Location: "page 1", Text: "A useful excerpt."},
	})

	for _, expected := range []string{
		"Answer in the language of the Question",
		"do not switch to the language of an excerpt",
		"cite the matching source ID exactly in square brackets",
		"on the relevant claim",
		"do not add a citation to every sentence",
		"Explain this simply.",
		"[D1] guide.pdf — page 1\nA useful excerpt.",
	} {
		if !strings.Contains(prompt, expected) {
			t.Errorf("document context does not contain %q", expected)
		}
	}
}
