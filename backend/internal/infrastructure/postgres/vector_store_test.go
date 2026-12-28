package postgres

import "testing"

func TestLexicalSearchQuery(t *testing.T) {
	query := lexicalSearchQuery("What is my enrollment num?")
	if query != "enrollment | num" {
		t.Fatalf("unexpected lexical query: %q", query)
	}
}
