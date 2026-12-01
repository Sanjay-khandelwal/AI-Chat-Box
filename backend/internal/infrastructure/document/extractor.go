package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	domain "ai-chat-box/internal/domain/document"
	"github.com/ledongthuc/pdf"
)

const (
	maxPDFPages       = 100
	maxDOCXXMLBytes   = 8 << 20
	maxDOCXEntryCount = 1000
)

type Extractor struct{}

var _ domain.Extractor = (*Extractor)(nil)

func NewExtractor() *Extractor {
	return &Extractor{}
}

func (extractor *Extractor) Extract(ctx context.Context, upload domain.Upload) ([]domain.Excerpt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	name := strings.ToLower(upload.Name)
	switch {
	case strings.HasSuffix(name, ".pdf"):
		return extractPDF(ctx, upload.Content)
	case strings.HasSuffix(name, ".docx"):
		return extractDOCX(upload.Content)
	case strings.HasSuffix(name, ".txt"),
		strings.HasSuffix(name, ".md"),
		strings.HasSuffix(name, ".markdown"):
		return extractText(upload.Content)
	default:
		return nil, domain.ErrUnsupportedDocument
	}
}

func extractText(content []byte) ([]domain.Excerpt, error) {
	if !utf8.Valid(content) {
		return nil, fmt.Errorf("%w: expected UTF-8 text", domain.ErrInvalidDocument)
	}
	text := strings.TrimSpace(string(content))
	if text == "" {
		return nil, domain.ErrNoText
	}
	return []domain.Excerpt{{Location: "document", Text: text}}, nil
}

func extractDOCX(content []byte) ([]domain.Excerpt, error) {
	archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid DOCX archive", domain.ErrInvalidDocument)
	}
	if len(archive.File) > maxDOCXEntryCount {
		return nil, domain.ErrDocumentTooLarge
	}

	var documentXML *zip.File
	var totalUncompressed uint64
	for _, file := range archive.File {
		if file.UncompressedSize64 > maxDOCXXMLBytes ||
			totalUncompressed > maxDOCXXMLBytes-file.UncompressedSize64 {
			return nil, domain.ErrDocumentTooLarge
		}
		totalUncompressed += file.UncompressedSize64
		if file.Name == "word/document.xml" {
			documentXML = file
		}
	}
	if documentXML == nil {
		return nil, fmt.Errorf("%w: DOCX document content is missing", domain.ErrInvalidDocument)
	}

	file, err := documentXML.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read DOCX content", domain.ErrInvalidDocument)
	}
	defer file.Close()

	xmlContent, err := io.ReadAll(io.LimitReader(file, maxDOCXXMLBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read DOCX content", domain.ErrInvalidDocument)
	}
	if len(xmlContent) > maxDOCXXMLBytes {
		return nil, domain.ErrDocumentTooLarge
	}

	var text strings.Builder
	decoder := xml.NewDecoder(bytes.NewReader(xmlContent))
	inText := false
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: malformed DOCX content", domain.ErrInvalidDocument)
		}

		switch token := token.(type) {
		case xml.StartElement:
			switch token.Name.Local {
			case "t":
				inText = true
			case "tab":
				text.WriteByte(' ')
			case "br":
				text.WriteByte('\n')
			}
		case xml.EndElement:
			switch token.Name.Local {
			case "t":
				inText = false
			case "p":
				text.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				text.Write([]byte(token))
			}
		}
	}

	plainText := strings.TrimSpace(text.String())
	if plainText == "" {
		return nil, domain.ErrNoText
	}
	return []domain.Excerpt{{Location: "document", Text: plainText}}, nil
}

func extractPDF(ctx context.Context, content []byte) ([]domain.Excerpt, error) {
	reader, err := pdf.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid PDF content", domain.ErrInvalidDocument)
	}
	if reader.NumPage() > maxPDFPages {
		return nil, domain.ErrDocumentTooLarge
	}

	excerpts := make([]domain.Excerpt, 0, reader.NumPage())
	for pageNumber := 1; pageNumber <= reader.NumPage(); pageNumber++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		page := reader.Page(pageNumber)
		if page.V.IsNull() {
			continue
		}
		rows, err := page.GetTextByRow()
		if err != nil {
			return nil, fmt.Errorf("%w: cannot extract PDF page %d", domain.ErrInvalidDocument, pageNumber)
		}

		var text strings.Builder
		for _, row := range rows {
			for _, word := range row.Content {
				if word.S != "" {
					text.WriteString(word.S)
					text.WriteByte(' ')
				}
			}
			text.WriteByte('\n')
		}
		if pageText := strings.TrimSpace(text.String()); pageText != "" {
			excerpts = append(excerpts, domain.Excerpt{
				Location: fmt.Sprintf("page %d", pageNumber),
				Text:     pageText,
			})
		}
	}
	return excerpts, nil
}
