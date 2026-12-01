package document

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	domain "ai-chat-box/internal/domain/document"
)

func TestExtractorReadsTextAndMarkdown(t *testing.T) {
	extractor := NewExtractor()
	for _, name := range []string{"notes.txt", "guide.md", "guide.markdown"} {
		excerpts, err := extractor.Extract(context.Background(), domain.Upload{
			Name:    name,
			Content: []byte("  technical notes  "),
		})
		if err != nil {
			t.Fatalf("Extract(%q) error = %v", name, err)
		}
		if len(excerpts) != 1 || excerpts[0].Text != "technical notes" {
			t.Errorf("Extract(%q) = %#v", name, excerpts)
		}
	}
}

func TestExtractorReadsDOCXText(t *testing.T) {
	var content bytes.Buffer
	archive := zip.NewWriter(&content)
	file, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatalf("create DOCX content: %v", err)
	}
	if _, err := file.Write([]byte(`<w:document xmlns:w="urn:test"><w:body><w:p><w:r><w:t>technical</w:t></w:r><w:r><w:t> document</w:t></w:r></w:p></w:body></w:document>`)); err != nil {
		t.Fatalf("write DOCX content: %v", err)
	}
	if err := archive.Close(); err != nil {
		t.Fatalf("close DOCX archive: %v", err)
	}

	excerpts, err := NewExtractor().Extract(context.Background(), domain.Upload{
		Name:    "spec.docx",
		Content: content.Bytes(),
	})
	if err != nil {
		t.Fatalf("Extract() error = %v", err)
	}
	if len(excerpts) != 1 || excerpts[0].Text != "technical document" {
		t.Errorf("Extract() = %#v", excerpts)
	}
}

func TestExtractorReadsPDFWithPageReference(t *testing.T) {
	content := makeTextPDF("supported text")
	excerpts, err := NewExtractor().Extract(context.Background(), domain.Upload{
		Name:    "guide.pdf",
		Content: content,
	})
	if err != nil {
		t.Fatalf("Extract() error = %v", err)
	}
	if len(excerpts) != 1 || excerpts[0].Location != "page 1" ||
		!strings.Contains(excerpts[0].Text, "supported text") {
		t.Errorf("Extract() = %#v", excerpts)
	}
}

func TestExtractorRejectsUnsupportedAndInvalidDocuments(t *testing.T) {
	extractor := NewExtractor()
	if _, err := extractor.Extract(context.Background(), domain.Upload{Name: "image.png"}); err != domain.ErrUnsupportedDocument {
		t.Errorf("unsupported document error = %v", err)
	}
	if _, err := extractor.Extract(context.Background(), domain.Upload{Name: "broken.docx", Content: []byte("not a zip")}); err == nil {
		t.Error("invalid DOCX error = nil")
	}
}

func makeTextPDF(text string) []byte {
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
	}

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF", len(offsets), xrefOffset)
	return pdf.Bytes()
}
