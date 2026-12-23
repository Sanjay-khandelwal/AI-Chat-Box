package document

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"ai-chat-box/internal/domain/llm"
	"golang.org/x/text/encoding/charmap"
)

const generateDocumentToolName = "generate_document"

var resumeSourceReferencePattern = regexp.MustCompile(`(?i)\s*\[d\d+\]`)

type documentTheme struct {
	primaryHex string
	accentHex  string
	lightHex   string
	mutedHex   string
	pdfPrimary string
	pdfAccent  string
	pdfLight   string
	pdfMuted   string
	pdfText    string
}

func chooseDocumentTheme(style, title, content string) (documentTheme, error) {
	style = strings.ToLower(strings.TrimSpace(style))
	if style == "" || style == "auto" {
		subject := strings.ToLower(title + " " + content)
		switch {
		case containsAny(subject, "architecture", "api", "engineering", "database", "software", "technical"):
			style = "technical"
		case containsAny(subject, "guide", "tutorial", "learning", "education", "workbook", "handbook"):
			style = "editorial"
		case containsAny(subject, "memo", "meeting notes", "brief", "minutes"):
			style = "minimal"
		default:
			style = "professional"
		}
	}
	switch style {
	case "professional":
		return documentTheme{
			primaryHex: "173B5E", accentHex: "28618A", lightHex: "EFF5FA", mutedHex: "52677D",
			pdfPrimary: "0.09 0.24 0.37", pdfAccent: "0.16 0.38 0.57", pdfLight: "0.93 0.96 0.99",
			pdfMuted: "0.32 0.40 0.49", pdfText: "0.15 0.21 0.29",
		}, nil
	case "technical":
		return documentTheme{
			primaryHex: "164E63", accentHex: "0F766E", lightHex: "E6F4F1", mutedHex: "486581",
			pdfPrimary: "0.09 0.31 0.39", pdfAccent: "0.06 0.46 0.43", pdfLight: "0.90 0.96 0.95",
			pdfMuted: "0.28 0.40 0.51", pdfText: "0.14 0.21 0.26",
		}, nil
	case "editorial":
		return documentTheme{
			primaryHex: "6B344C", accentHex: "A15C38", lightHex: "FCF1EA", mutedHex: "6D5A5A",
			pdfPrimary: "0.42 0.20 0.30", pdfAccent: "0.63 0.36 0.22", pdfLight: "0.99 0.95 0.92",
			pdfMuted: "0.43 0.35 0.35", pdfText: "0.21 0.18 0.19",
		}, nil
	case "minimal":
		return documentTheme{
			primaryHex: "374151", accentHex: "667085", lightHex: "F2F4F7", mutedHex: "687385",
			pdfPrimary: "0.22 0.25 0.32", pdfAccent: "0.40 0.44 0.52", pdfLight: "0.95 0.96 0.97",
			pdfMuted: "0.41 0.45 0.52", pdfText: "0.16 0.19 0.24",
		}, nil
	default:
		return documentTheme{}, fmt.Errorf("unsupported document style %q", style)
	}
}

func containsAny(value string, phrases ...string) bool {
	var normalized strings.Builder
	pendingSpace := true
	for _, character := range strings.ToLower(value) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			normalized.WriteRune(character)
			pendingSpace = false
		} else if !pendingSpace {
			normalized.WriteByte(' ')
			pendingSpace = true
		}
	}
	text := " " + strings.TrimSpace(normalized.String()) + " "
	for _, phrase := range phrases {
		if strings.Contains(text, " "+phrase+" ") {
			return true
		}
	}
	return false
}

type Generator struct {
	store llm.GeneratedDocumentStore
}

var _ llm.ToolProvider = (*Generator)(nil)
var _ llm.DocumentGenerator = (*Generator)(nil)
var _ llm.ConversationDocumentToolProvider = (*Generator)(nil)

func NewGenerator(store llm.GeneratedDocumentStore) (*Generator, error) {
	if store == nil {
		return nil, errors.New("generated document store is required")
	}
	return &Generator{store: store}, nil
}

func (generator *Generator) ListTools(_ context.Context, userID string) ([]llm.Tool, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, nil
	}
	return []llm.Tool{{
		Name:        generateDocumentToolName,
		Description: "Create a downloadable DOCX, PDF, or Markdown document with a content-matched style, diagrams, or ATS-friendly resume layout.",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"title":{"type":"string","description":"Document title"},
				"content":{"type":"string","description":"Full document content in Markdown"},
				"format":{"type":"string","enum":["docx","pdf","md","markdown"],"description":"Output format"},
				"documentType":{"type":"string","enum":["document","resume"],"description":"Use resume for an ATS-friendly professional resume layout"},
				"style":{"type":"string","enum":["auto","professional","technical","editorial","minimal"],"description":"Choose the visual theme that best matches the document"}
			},
			"required":["title","content","format"]
		}`),
	}}, nil
}

func (generator *Generator) CallTool(
	ctx context.Context,
	userID string,
	name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	return generator.CallToolInConversation(ctx, userID, "", name, arguments)
}

func (generator *Generator) CallToolInConversation(
	ctx context.Context,
	userID, conversationID, name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	if name != generateDocumentToolName {
		return llm.ToolResult{}, fmt.Errorf("unsupported document tool %q", name)
	}
	if strings.TrimSpace(userID) == "" {
		return documentToolError("authenticated account ID is missing"), nil
	}
	var input struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Format  string `json:"format"`
		Type    string `json:"documentType"`
		Style   string `json:"style"`
	}
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return documentToolError("invalid document tool arguments"), nil
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return documentToolError("document tool arguments must contain one JSON object"), nil
	}
	if strings.TrimSpace(input.Title) == "" || strings.TrimSpace(input.Content) == "" {
		return documentToolError("document title and content are required"), nil
	}
	var document llm.GeneratedDocument
	var err error
	switch strings.ToLower(strings.TrimSpace(input.Type)) {
	case "", "document":
		document, err = generator.generateWithStyle(
			ctx, userID, conversationID, input.Title, input.Content, input.Format, input.Style,
		)
	case "resume":
		document, err = generator.generateResume(ctx, userID, conversationID, input.Title, input.Content, input.Format)
	default:
		return documentToolError(fmt.Sprintf("unsupported document type %q", input.Type)), nil
	}
	if err != nil {
		return documentToolError(err.Error()), nil
	}
	response, err := json.Marshal(map[string]string{
		"documentUrl":    "/documents/" + url.PathEscape(document.ID),
		"conversationId": document.ConversationID,
		"name":           document.Name,
		"format":         document.Format,
	})
	if err != nil {
		return llm.ToolResult{}, fmt.Errorf("encode document tool response: %w", err)
	}
	return llm.ToolResult{Response: response}, nil
}

func (generator *Generator) Generate(
	ctx context.Context,
	userID, conversationID, title, content, format string,
) (llm.GeneratedDocument, error) {
	return generator.generate(ctx, userID, conversationID, title, content, format, false, "auto")
}

func (generator *Generator) generateWithStyle(
	ctx context.Context,
	userID, conversationID, title, content, format, style string,
) (llm.GeneratedDocument, error) {
	return generator.generate(ctx, userID, conversationID, title, content, format, false, style)
}

func (generator *Generator) generateResume(
	ctx context.Context,
	userID, conversationID, title, content, format string,
) (llm.GeneratedDocument, error) {
	return generator.generate(ctx, userID, conversationID, title, content, format, true, "professional")
}

func (generator *Generator) generate(
	ctx context.Context,
	userID, conversationID, title, content, format string,
	resume bool,
	style string,
) (llm.GeneratedDocument, error) {
	if strings.TrimSpace(userID) == "" {
		return llm.GeneratedDocument{}, errors.New("authenticated account ID is missing")
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "markdown" {
		format = "md"
	}
	title = stripInternalAttachmentMarkers(strings.TrimSpace(title))
	content = stripInternalAttachmentMarkers(strings.TrimSpace(content))
	if resume {
		content = resumeSourceReferencePattern.ReplaceAllString(content, "")
	}
	if title == "" || content == "" {
		return llm.GeneratedDocument{}, errors.New("document title and content are required")
	}
	theme, err := chooseDocumentTheme(style, title, content)
	if err != nil {
		return llm.GeneratedDocument{}, err
	}

	var data []byte
	var contentType, extension string
	switch format {
	case "md":
		data = buildMarkdown(title, content)
		contentType = "text/markdown"
		extension = "md"
	case "pdf":
		if resume {
			data = buildResumePDF(title, content)
		} else {
			data = buildPDFWithTheme(title, content, theme)
		}
		contentType = "application/pdf"
		extension = "pdf"
	case "docx":
		var err error
		if resume {
			data, err = buildResumeDOCX(title, content)
		} else {
			data, err = buildDOCXWithTheme(title, content, false, theme)
		}
		if err != nil {
			return llm.GeneratedDocument{}, err
		}
		contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		extension = "docx"
	default:
		return llm.GeneratedDocument{}, fmt.Errorf("unsupported document format %q", format)
	}
	name := safeDocumentName(title) + "." + extension
	id, err := newDocumentID()
	if err != nil {
		return llm.GeneratedDocument{}, err
	}
	document := llm.GeneratedDocument{
		ID: id, ConversationID: conversationID,
		Name: name, Format: format, ContentType: contentType, Data: data,
	}
	if err := generator.store.Save(ctx, userID, conversationID, document); err != nil {
		return llm.GeneratedDocument{}, fmt.Errorf("store generated document: %w", err)
	}
	return document, nil
}

func (generator *Generator) Document(ctx context.Context, userID, id string) (llm.GeneratedDocument, error) {
	return generator.store.Get(ctx, userID, id)
}

func safeDocumentName(title string) string {
	name := strings.ToLower(strings.TrimSpace(title))
	var result strings.Builder
	lastDash := false
	for _, r := range name {
		allowed := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if allowed {
			result.WriteRune(r)
			lastDash = false
		} else if !lastDash {
			result.WriteByte('-')
			lastDash = true
		}
	}
	name = strings.Trim(result.String(), "-")
	if name == "" {
		name = "document"
	}
	return name
}

func stripInternalAttachmentMarkers(value string) string {
	const marker = "#attachment:"
	lowerValue := strings.ToLower(value)
	for {
		start := strings.Index(lowerValue, marker)
		if start < 0 {
			return strings.TrimSpace(value)
		}
		end := strings.IndexAny(value[start:], "\r\n")
		if end < 0 {
			value = value[:start]
		} else {
			value = value[:start] + value[start+end:]
		}
		lowerValue = strings.ToLower(value)
	}
}

func newDocumentID() (string, error) {
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", fmt.Errorf("create document ID: %w", err)
	}
	return hex.EncodeToString(random[:]), nil
}

func documentToolError(message string) llm.ToolResult {
	response, _ := json.Marshal(map[string]string{"error": message})
	return llm.ToolResult{Response: response, IsError: true}
}

func buildDOCX(title, content string) ([]byte, error) {
	return buildDOCXWithLayout(title, content, false, "professional")
}

func buildResumeDOCX(title, content string) ([]byte, error) {
	return buildDOCXWithLayout(title, content, true, "professional")
}

func buildDOCXWithLayout(title, content string, resume bool, style string) ([]byte, error) {
	theme, err := chooseDocumentTheme(style, title, content)
	if err != nil {
		return nil, err
	}
	return buildDOCXWithTheme(title, content, resume, theme)
}

func buildDOCXWithTheme(title, content string, resume bool, theme documentTheme) ([]byte, error) {
	documentXML := docxDocumentXML(title, content, theme)
	stylesXML := themedDocxStylesXML(theme)
	if resume {
		documentXML = resumeDOCXDocumentXML(title, content)
		stylesXML = strings.TrimSuffix(stylesXML, "</w:styles>") + resumeDOCXStylesXML + "</w:styles>"
	}
	var output bytes.Buffer
	writer := zip.NewWriter(&output)
	files := map[string]string{
		"[Content_Types].xml":          `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`,
		"_rels/.rels":                  `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"word/styles.xml":              stylesXML,
		"word/document.xml":            documentXML,
	}
	for name, body := range files {
		file, err := writer.Create(name)
		if err != nil {
			return nil, fmt.Errorf("create DOCX %s: %w", name, err)
		}
		if _, err := io.WriteString(file, body); err != nil {
			return nil, fmt.Errorf("write DOCX %s: %w", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("close DOCX: %w", err)
	}
	return output.Bytes(), nil
}

func resumeDOCXDocumentXML(title, content string) string {
	name, blocks := resumeNameAndBlocks(title, parseDocumentBlocks(content))
	var paragraphs strings.Builder
	paragraphs.WriteString(docxParagraph("ResumeName", name))
	for index, block := range blocks {
		if index == 0 && block.kind == "paragraph" && isResumeContactLine(block.text) {
			paragraphs.WriteString(docxParagraph("ResumeContact", block.text))
			continue
		}
		switch block.kind {
		case "heading":
			switch {
			case block.level <= 2:
				paragraphs.WriteString(docxParagraph("ResumeSection", strings.ToUpper(block.text)))
			default:
				paragraphs.WriteString(docxParagraph("ResumeRole", block.text))
			}
		case "bullet":
			paragraphs.WriteString(docxParagraph("ResumeBullet", "-  "+block.text))
		case "number":
			paragraphs.WriteString(docxParagraph("ResumeBullet", block.text))
		case "rule":
			continue
		case "diagram":
			continue
		default:
			paragraphs.WriteString(docxParagraph("ResumeBody", block.text))
		}
	}
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
		paragraphs.String() + `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="720" w:right="900" w:bottom="720" w:left="900" w:header="360" w:footer="360"/></w:sectPr></w:body></w:document>`
}

func docxDocumentXML(title, content string, theme documentTheme) string {
	var paragraphs strings.Builder
	paragraphs.WriteString(docxCoverPanel(title, content, theme))
	paragraphs.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	for _, block := range parseDocumentBlocks(content) {
		switch block.kind {
		case "heading":
			level := block.level
			if level > 3 {
				level = 3
			}
			style := fmt.Sprintf("Heading%d", level)
			paragraphs.WriteString(docxParagraph(style, block.text))
		case "bullet":
			paragraphs.WriteString(docxParagraph("ListParagraph", "•  "+block.text))
		case "number":
			paragraphs.WriteString(docxParagraph("ListParagraph", block.text))
		case "rule":
			paragraphs.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="CBD8E5"/></w:pBdr></w:pPr></w:p>`)
		case "diagram":
			paragraphs.WriteString(docxFlowDiagram(block.diagram, theme))
		default:
			paragraphs.WriteString(docxParagraph("Normal", block.text))
		}
	}
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` +
		paragraphs.String() + `<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720"/></w:sectPr></w:body></w:document>`
}

func docxCoverPanel(title, content string, theme documentTheme) string {
	panel := `<w:tbl><w:tblPr><w:tblW w:w="8400" w:type="dxa"/><w:jc w:val="center"/><w:tblBorders><w:top w:val="single" w:sz="16" w:color="28618A"/><w:left w:val="single" w:sz="16" w:color="28618A"/><w:bottom w:val="single" w:sz="16" w:color="28618A"/><w:right w:val="single" w:sz="16" w:color="28618A"/></w:tblBorders><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="8400"/></w:tblGrid><w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr><w:tcW w:w="8400" w:type="dxa"/><w:shd w:fill="EFF5FA"/><w:tcMar><w:top w:w="600" w:type="dxa"/><w:left w:w="640" w:type="dxa"/><w:bottom w:w="600" w:type="dxa"/><w:right w:w="640" w:type="dxa"/></w:tcMar></w:tcPr><w:p><w:pPr><w:pStyle w:val="CoverPanelLabel"/></w:pPr><w:r><w:t>DOCUMENT OVERVIEW</w:t></w:r></w:p><w:p><w:pPr><w:pStyle w:val="CoverPanelTitle"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlEscape(title) + `</w:t></w:r></w:p><w:p><w:pPr><w:pStyle w:val="CoverPanelSubtitle"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlEscape(coverSubtitle(content)) + `</w:t></w:r></w:p><w:p><w:pPr><w:pStyle w:val="CoverPanelDate"/></w:pPr><w:r><w:t xml:space="preserve">Prepared ` + time.Now().Format("January 2, 2006") + `</w:t></w:r></w:p></w:tc></w:tr></w:tbl>`
	return strings.NewReplacer(
		"28618A", theme.accentHex,
		"EFF5FA", theme.lightHex,
	).Replace(panel)
}

func docxFlowDiagram(nodes []string, theme documentTheme) string {
	var table strings.Builder
	table.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="8400" w:type="dxa"/><w:jc w:val="center"/><w:tblBorders><w:top w:val="single" w:sz="8" w:color="28618A"/><w:left w:val="single" w:sz="8" w:color="28618A"/><w:bottom w:val="single" w:sz="8" w:color="28618A"/><w:right w:val="single" w:sz="8" w:color="28618A"/><w:insideH w:val="single" w:sz="8" w:color="28618A"/><w:insideV w:val="nil"/></w:tblBorders><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid><w:gridCol w:w="8400"/></w:tblGrid>`)
	for index, node := range nodes {
		table.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr><w:tcW w:w="8400" w:type="dxa"/><w:shd w:fill="EFF5FA"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:before="80" w:after="80"/></w:pPr><w:r><w:rPr><w:b/><w:color w:val="173B5E"/><w:sz w:val="21"/></w:rPr><w:t xml:space="preserve">` +
			xmlEscape(node) + `</w:t></w:r></w:p></w:tc></w:tr>`)
		if index < len(nodes)-1 {
			table.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr><w:tc><w:tcPr><w:tcW w:w="8400" w:type="dxa"/><w:tcBorders><w:top w:val="nil"/><w:left w:val="nil"/><w:bottom w:val="nil"/><w:right w:val="nil"/></w:tcBorders></w:tcPr><w:p><w:pPr><w:jc w:val="center"/><w:spacing w:before="0" w:after="0"/></w:pPr><w:r><w:rPr><w:b/><w:color w:val="28618A"/><w:sz w:val="24"/></w:rPr><w:t>↓</w:t></w:r></w:p></w:tc></w:tr>`)
		}
	}
	table.WriteString(`</w:tbl>`)
	return strings.NewReplacer(
		"28618A", theme.accentHex,
		"EFF5FA", theme.lightHex,
		"173B5E", theme.primaryHex,
	).Replace(table.String())
}

func docxParagraph(style, text string) string {
	return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr><w:r><w:t xml:space="preserve">` +
		xmlEscape(text) + `</w:t></w:r></w:p>`
}

const docxStylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Aptos" w:hAnsi="Aptos"/><w:color w:val="263547"/><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="320" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:jc w:val="center"/><w:spacing w:before="3600" w:after="260"/></w:pPr><w:rPr><w:rFonts w:ascii="Aptos Display" w:hAnsi="Aptos Display"/><w:b/><w:color w:val="173B5E"/><w:sz w:val="44"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Subtitle"><w:name w:val="Subtitle"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="320"/></w:pPr><w:rPr><w:color w:val="52677D"/><w:sz w:val="24"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverDate"><w:name w:val="Cover Date"/><w:pPr><w:jc w:val="center"/></w:pPr><w:rPr><w:color w:val="718096"/><w:sz w:val="20"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverPanelLabel"><w:name w:val="Cover Panel Label"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="240"/></w:pPr><w:rPr><w:b/><w:color w:val="28618A"/><w:sz w:val="18"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverPanelTitle"><w:name w:val="Cover Panel Title"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="240"/></w:pPr><w:rPr><w:rFonts w:ascii="Aptos Display" w:hAnsi="Aptos Display"/><w:b/><w:color w:val="173B5E"/><w:sz w:val="38"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverPanelSubtitle"><w:name w:val="Cover Panel Subtitle"/><w:pPr><w:jc w:val="center"/><w:spacing w:after="560"/></w:pPr><w:rPr><w:color w:val="52677D"/><w:sz w:val="24"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="CoverPanelDate"><w:name w:val="Cover Panel Date"/><w:pPr><w:jc w:val="center"/></w:pPr><w:rPr><w:color w:val="718096"/><w:sz w:val="20"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/><w:pPr><w:keepNext/><w:spacing w:before="360" w:after="140"/></w:pPr><w:rPr><w:b/><w:color w:val="173B5E"/><w:sz w:val="32"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/><w:pPr><w:keepNext/><w:spacing w:before="260" w:after="100"/></w:pPr><w:rPr><w:b/><w:color w:val="28618A"/><w:sz w:val="26"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading3"><w:name w:val="heading 3"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/><w:pPr><w:keepNext/><w:spacing w:before="200" w:after="80"/></w:pPr><w:rPr><w:b/><w:color w:val="40566D"/><w:sz w:val="23"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:pPr><w:ind w:left="360" w:hanging="180"/><w:spacing w:after="100"/></w:pPr></w:style>
</w:styles>`

func themedDocxStylesXML(theme documentTheme) string {
	return strings.NewReplacer(
		"173B5E", theme.primaryHex,
		"28618A", theme.accentHex,
		"EFF5FA", theme.lightHex,
		"52677D", theme.mutedHex,
		"718096", theme.mutedHex,
		"40566D", theme.accentHex,
		"CBD8E5", theme.lightHex,
	).Replace(docxStylesXML)
}

const resumeDOCXStylesXML = `
<w:style w:type="paragraph" w:styleId="ResumeName"><w:name w:val="Resume Name"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="60"/></w:pPr><w:rPr><w:rFonts w:ascii="Aptos Display" w:hAnsi="Aptos Display"/><w:b/><w:color w:val="173B5E"/><w:sz w:val="36"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ResumeContact"><w:name w:val="Resume Contact"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="180"/></w:pPr><w:rPr><w:color w:val="52677D"/><w:sz w:val="18"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ResumeSection"><w:name w:val="Resume Section"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="300" w:after="160"/><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="3" w:color="28618A"/></w:pBdr></w:pPr><w:rPr><w:b/><w:color w:val="173B5E"/><w:sz w:val="23"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ResumeRole"><w:name w:val="Resume Role"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="140" w:after="60"/></w:pPr><w:rPr><w:b/><w:color w:val="263547"/><w:sz w:val="21"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ResumeBody"><w:name w:val="Resume Body"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="100" w:line="260"/></w:pPr><w:rPr><w:sz w:val="20"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="ResumeBullet"><w:name w:val="Resume Bullet"/><w:basedOn w:val="ResumeBody"/><w:pPr><w:ind w:left="300" w:hanging="180"/><w:spacing w:after="80" w:line="250"/></w:pPr></w:style>`

func xmlEscape(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return replacer.Replace(value)
}

func buildPDF(title, content string) []byte {
	theme, _ := chooseDocumentTheme("professional", title, content)
	return buildPDFWithTheme(title, content, theme)
}

func buildPDFWithTheme(title, content string, theme documentTheme) []byte {
	pages := []string{pdfCoverPage(title, content, theme)}
	bodyPage, y := pdfBodyPage(title, theme), 754.0
	for _, block := range parseDocumentBlocks(content) {
		if block.kind == "diagram" {
			if y-flowDiagramHeight(block.diagram) < 65 {
				pages = append(pages, bodyPage.String())
				bodyPage, y = pdfBodyPage(title, theme), 754
			}
			y = pdfFlowDiagram(bodyPage, y, block.diagram, theme)
			continue
		}
		if block.kind == "rule" {
			if y < 70 {
				pages = append(pages, bodyPage.String())
				bodyPage, y = pdfBodyPage(title, theme), 754
			}
			fmt.Fprintf(bodyPage, "%s RG 0.7 w 72 %.1f m 523 %.1f l S\n", theme.pdfLight, y, y)
			y -= 18
			continue
		}
		size, font, color, x, gap := 11, "F1", theme.pdfText, 72.0, 15.0
		text := block.text
		switch block.kind {
		case "heading":
			size, font, color = 12, "F2", theme.pdfPrimary
			gap = 20
			if block.level == 1 {
				size, gap = 18, 26
			} else if block.level == 2 {
				size, gap = 14, 22
			}
			y -= 8
		case "bullet":
			text = "-  " + text
			x, gap = 90, 15
		case "number":
			x, gap = 90, 16
		}
		lines := wrapPDFText(text, 451-(x-72), float64(size))
		for _, line := range lines {
			if y < 62 {
				pages = append(pages, bodyPage.String())
				bodyPage, y = pdfBodyPage(title, theme), 754
			}
			pdfText(bodyPage, x, y, size, font, color, line)
			y -= gap
		}
		y -= 5
	}
	pages = append(pages, bodyPage.String())
	for index := 1; index < len(pages); index++ {
		var page strings.Builder
		page.WriteString(pages[index])
		page.WriteString(theme.pdfMuted + " rg\n")
		pdfText(&page, 72, 34, 9, "F1", theme.pdfMuted, "AI Chat Box")
		pdfText(&page, 470, 34, 9, "F1", theme.pdfMuted,
			fmt.Sprintf("%d / %d", index+1, len(pages)))
		pages[index] = page.String()
	}
	return assemblePDF(pages)
}

func flowDiagramHeight(nodes []string) float64 {
	height := 0.0
	for _, node := range nodes {
		lines := wrapPDFText(node, 320, 10)
		boxHeight := maxFloat(32, float64(len(lines))*13+14)
		height += boxHeight + 22
	}
	return height
}

func pdfFlowDiagram(page *strings.Builder, y float64, nodes []string, theme documentTheme) float64 {
	const boxWidth = 360.0
	const boxCenter = 297.5
	const fontSize = 10
	left := boxCenter - boxWidth/2
	for index, node := range nodes {
		lines := wrapPDFText(node, boxWidth-32, fontSize)
		boxHeight := maxFloat(32, float64(len(lines))*13+14)
		bottom := y - boxHeight
		fmt.Fprintf(page, "q %s rg %s RG 0.9 w %.1f %.1f %.1f %.1f re B Q\n",
			theme.pdfLight, theme.pdfAccent, left, bottom, boxWidth, boxHeight)
		textY := bottom + boxHeight - 12
		for _, line := range lines {
			textX := boxCenter - float64(len([]rune(line)))*fontSize*0.26
			pdfText(page, textX, textY, fontSize, "F2", theme.pdfPrimary, line)
			textY -= 13
		}
		if index < len(nodes)-1 {
			arrowY := bottom - 14
			fmt.Fprintf(page, "%s RG 1.1 w %.1f %.1f m %.1f %.1f l S\n", theme.pdfAccent, boxCenter, bottom, boxCenter, arrowY)
			fmt.Fprintf(page, "%.1f %.1f m %.1f %.1f l S\n", boxCenter-4, arrowY+5, boxCenter, arrowY)
			fmt.Fprintf(page, "%.1f %.1f m %.1f %.1f l S\n", boxCenter+4, arrowY+5, boxCenter, arrowY)
		}
		y = bottom - 22
	}
	return y - 8
}

func maxFloat(first, second float64) float64 {
	if first > second {
		return first
	}
	return second
}

func buildResumePDF(title, content string) []byte {
	name, blocks := resumeNameAndBlocks(title, parseDocumentBlocks(content))
	pages := make([]string, 0, 2)
	page, y := resumePDFPage(name, true), 732.0
	for index, block := range blocks {
		if index == 0 && block.kind == "paragraph" && isResumeContactLine(block.text) {
			for _, line := range wrapPDFText(block.text, 495, 9) {
				pdfText(page, 50, y, 9, "F1", "0.32 0.40 0.49", line)
				y -= 12
			}
			y -= 8
			continue
		}
		if block.kind == "rule" {
			continue
		}
		if block.kind == "diagram" {
			continue
		}
		size, font, color, x, gap := 10, "F1", "0.15 0.21 0.29", 50.0, 13.0
		text := block.text
		sectionHeading := false
		switch block.kind {
		case "heading":
			if block.level <= 2 {
				size, font, color, gap = 11, "F2", "0.09 0.24 0.37", 25
				text = strings.ToUpper(text)
				sectionHeading = true
				y -= 10
			} else {
				size, font, gap = 10, "F2", 14
				y -= 5
			}
		case "bullet":
			text = "-  " + text
			x, gap = 65, 13
		case "number":
			x, gap = 65, 13
		}
		lines := wrapPDFText(text, 495-(x-50), float64(size))
		for lineIndex, line := range lines {
			if y < 55 {
				pages = append(pages, resumePDFFooter(page, len(pages)+1))
				page, y = resumePDFPage(name, false), 752
			}
			pdfText(page, x, y, size, font, color, line)
			y -= gap
			if sectionHeading && lineIndex == len(lines)-1 {
				fmt.Fprintf(page, "0.78 0.84 0.89 RG 0.6 w 50 %.1f m 545 %.1f l S\n", y+19, y+19)
			}
		}
		y -= 2
	}
	pages = append(pages, resumePDFFooter(page, len(pages)+1))
	return assemblePDF(pages)
}

func resumePDFPage(name string, firstPage bool) *strings.Builder {
	page := &strings.Builder{}
	if firstPage {
		pdfText(page, 50, 785, 25, "F2", "0.09 0.24 0.37", name)
		fmt.Fprintf(page, "0.12 0.39 0.60 RG 1.4 w 50 765 m 545 765 l S\n")
		return page
	}
	pdfText(page, 50, 805, 9, "F2", "0.35 0.42 0.50", name)
	fmt.Fprintf(page, "0.80 0.85 0.90 RG 0.6 w 50 790 m 545 790 l S\n")
	return page
}

func resumePDFFooter(page *strings.Builder, pageNumber int) string {
	pdfText(page, 50, 30, 8, "F1", "0.35 0.42 0.50", fmt.Sprintf("%d", pageNumber))
	return page.String()
}

func resumeNameAndBlocks(title string, blocks []documentBlock) (string, []documentBlock) {
	name := title
	if len(blocks) > 0 && blocks[0].kind == "heading" && !isResumeSectionHeading(blocks[0].text) {
		name = blocks[0].text
		blocks = blocks[1:]
	}
	return name, blocks
}

func isResumeSectionHeading(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "summary", "professional summary", "profile", "professional profile", "experience",
		"work experience", "professional experience", "education", "skills",
		"technical skills", "projects", "certifications", "awards", "publications",
		"leadership", "volunteer experience", "additional information":
		return true
	default:
		return false
	}
}

func isResumeContactLine(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(text, "@") || strings.Contains(text, "|") ||
		strings.Contains(lower, "linkedin.com") || strings.Contains(lower, "github.com") ||
		strings.Contains(lower, "phone:") || strings.Contains(lower, "email:")
}

func pdfEscape(value string) string {
	var escaped strings.Builder
	for _, character := range value {
		if unicode.IsControl(character) {
			escaped.WriteByte(' ')
			continue
		}
		encoded, err := charmap.Windows1252.NewEncoder().Bytes([]byte(string(character)))
		if err != nil {
			encoded = []byte{'?'}
		}
		for _, value := range encoded {
			switch value {
			case '\\', '(', ')':
				escaped.WriteByte('\\')
			}
			escaped.WriteByte(value)
		}
	}
	return escaped.String()
}

type documentBlock struct {
	kind    string
	text    string
	level   int
	diagram []string
}

func parseDocumentBlocks(content string) []documentBlock {
	var blocks []documentBlock
	var mermaidLines []string
	inMermaid := false
	for _, sourceLine := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(sourceLine)
		if inMermaid {
			if strings.HasPrefix(line, "```") {
				if nodes := parseFlowchartNodes(mermaidLines); len(nodes) > 0 {
					blocks = append(blocks, documentBlock{kind: "diagram", diagram: nodes})
				} else {
					blocks = append(blocks, documentBlock{kind: "paragraph", text: strings.Join(mermaidLines, " ")})
				}
				mermaidLines = nil
				inMermaid = false
			} else {
				mermaidLines = append(mermaidLines, line)
			}
			continue
		}
		if strings.EqualFold(line, "```mermaid") {
			inMermaid = true
			mermaidLines = nil
			continue
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "```") {
			continue
		}
		if strings.Trim(line, "-*_ ") == "" && len(line) >= 3 {
			blocks = append(blocks, documentBlock{kind: "rule"})
			continue
		}
		if strings.HasPrefix(line, "#") {
			level := 0
			for level < len(line) && level < 6 && line[level] == '#' {
				level++
			}
			if level < len(line) && line[level] == ' ' {
				blocks = append(blocks, documentBlock{
					kind: "heading", text: stripMarkdown(line[level:]), level: level,
				})
				continue
			}
		}
		if len(line) > 2 && (strings.HasPrefix(line, "- ") ||
			strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "+ ")) {
			blocks = append(blocks, documentBlock{kind: "bullet", text: stripMarkdown(line[2:])})
			continue
		}
		if number, rest, ok := numberedDocumentItem(line); ok {
			blocks = append(blocks, documentBlock{kind: "number", text: number + ".  " + stripMarkdown(rest)})
			continue
		}
		blocks = append(blocks, documentBlock{kind: "paragraph", text: stripMarkdown(line)})
	}
	if inMermaid {
		if nodes := parseFlowchartNodes(mermaidLines); len(nodes) > 0 {
			blocks = append(blocks, documentBlock{kind: "diagram", diagram: nodes})
		} else {
			blocks = append(blocks, documentBlock{kind: "paragraph", text: strings.Join(mermaidLines, " ")})
		}
	}
	return blocks
}

func parseFlowchartNodes(lines []string) []string {
	ids := make([]string, 0, 6)
	labels := make(map[string]string, 6)
	incoming := make(map[string]string, 6)
	outgoing := make(map[string]string, 6)
	edgeCount := 0
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, ";"))
		lower := strings.ToLower(line)
		if line == "" || strings.HasPrefix(lower, "flowchart ") || strings.HasPrefix(lower, "graph ") {
			continue
		}
		if strings.Contains(line, "|") {
			return nil
		}
		line = strings.NewReplacer("-.->", "|", "==>", "|", "-->", "|", "---", "|").Replace(line)
		tokens := strings.Split(line, "|")
		lineIDs := make([]string, 0, len(tokens))
		for _, token := range tokens {
			token = strings.TrimSpace(token)
			if token == "" {
				continue
			}
			id, label, ok := parseFlowchartNode(token)
			if !ok {
				continue
			}
			if existing, exists := labels[id]; exists {
				if existing == id && label != id {
					labels[id] = label
				}
			} else {
				ids = append(ids, id)
				labels[id] = label
				if len(ids) > 8 {
					return nil
				}
			}
			lineIDs = append(lineIDs, id)
		}
		for index := 0; index+1 < len(lineIDs); index++ {
			from, to := lineIDs[index], lineIDs[index+1]
			if (outgoing[from] != "" && outgoing[from] != to) ||
				(incoming[to] != "" && incoming[to] != from) {
				return nil
			}
			outgoing[from], incoming[to] = to, from
			edgeCount++
		}
	}
	if edgeCount > 0 {
		start := ""
		for _, id := range ids {
			if incoming[id] == "" {
				if start != "" {
					return nil
				}
				start = id
			}
		}
		if start == "" {
			return nil
		}
		ordered := make([]string, 0, len(ids))
		seen := make(map[string]bool, len(ids))
		for id := start; id != ""; id = outgoing[id] {
			if seen[id] {
				return nil
			}
			seen[id] = true
			ordered = append(ordered, labels[id])
		}
		if len(ordered) != len(ids) {
			return nil
		}
		return ordered
	}
	nodes := make([]string, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, labels[id])
	}
	return nodes
}

func parseFlowchartNode(token string) (string, string, bool) {
	token = strings.TrimSpace(strings.TrimSuffix(token, ";"))
	if token == "" {
		return "", "", false
	}
	opening := strings.IndexAny(token, "[({")
	if opening < 0 {
		id := strings.TrimSpace(token)
		return id, id, id != ""
	}
	id := strings.TrimSpace(token[:opening])
	if id == "" {
		return "", "", false
	}
	closing := map[byte]byte{'[': ']', '(': ')', '{': '}'}[token[opening]]
	end := strings.LastIndexByte(token, closing)
	if end <= opening {
		return id, id, true
	}
	label := strings.TrimSpace(token[opening+1 : end])
	label = strings.Trim(label, `"'`)
	if label == "" {
		label = id
	}
	return id, stripMarkdown(label), true
}

func numberedDocumentItem(line string) (string, string, bool) {
	index := 0
	for index < len(line) && line[index] >= '0' && line[index] <= '9' {
		index++
	}
	if index == 0 || index+1 >= len(line) ||
		(line[index] != '.' && line[index] != ')') || line[index+1] != ' ' {
		return "", "", false
	}
	return line[:index], strings.TrimSpace(line[index+2:]), true
}

func stripMarkdown(text string) string {
	for _, marker := range []string{"**", "__", "~~", "`", "*", "_"} {
		text = strings.ReplaceAll(text, marker, "")
	}
	return strings.TrimSpace(text)
}

func buildMarkdown(title, content string) []byte {
	firstLine := strings.TrimSpace(strings.SplitN(strings.TrimSpace(content), "\n", 2)[0])
	firstHeading := strings.TrimSpace(strings.TrimLeft(firstLine, "#"))
	if strings.EqualFold(firstHeading, title) {
		return []byte(content)
	}
	return []byte("# " + title + "\n\n_" + "Prepared " + time.Now().Format("January 2, 2006") + "_\n\n---\n\n" + content)
}

func coverSubtitle(content string) string {
	for _, block := range parseDocumentBlocks(content) {
		if block.kind == "paragraph" {
			lines := wrapPDFText(block.text, 440, 15)
			subtitle := strings.Join(lines, " ")
			runes := []rune(subtitle)
			if len(runes) > 150 {
				subtitle = string(runes[:147]) + "..."
			}
			return subtitle
		}
	}
	return "A professionally formatted document"
}

func pdfCoverPage(title, content string, theme documentTheme) string {
	var page strings.Builder
	page.WriteString(theme.pdfPrimary + " rg\n")
	pdfText(&page, 72, 760, 11, "F2", theme.pdfPrimary, "AI CHAT BOX  /  GENERATED DOCUMENT")
	fmt.Fprintf(&page, "q %s rg %s RG 1.2 w 72 285 451 410 re B Q\n", theme.pdfLight, theme.pdfAccent)
	pdfText(&page, 96, 660, 10, "F2", theme.pdfAccent, "DOCUMENT OVERVIEW")
	y := 615.0
	for _, line := range wrapPDFText(title, 405, 28) {
		pdfText(&page, 96, y, 28, "F2", theme.pdfPrimary, line)
		y -= 36
	}
	y -= 10
	for _, line := range wrapPDFText(coverSubtitle(content), 405, 13) {
		pdfText(&page, 96, y, 13, "F1", theme.pdfMuted, line)
		y -= 19
	}
	fmt.Fprintf(&page, "%s RG 0.6 w 96 350 m 499 350 l S\n", theme.pdfAccent)
	pdfText(&page, 96, 320, 9, "F1", theme.pdfMuted, "Prepared "+time.Now().Format("January 2, 2006"))
	fmt.Fprintf(&page, "%s RG 0.7 w 72 105 m 523 105 l S\n", theme.pdfLight)
	return page.String()
}

func pdfBodyPage(title string, theme documentTheme) *strings.Builder {
	page := &strings.Builder{}
	pdfText(page, 72, 805, 9, "F2", theme.pdfMuted, title)
	fmt.Fprintf(page, "%s RG 0.6 w 72 790 m 523 790 l S\n", theme.pdfLight)
	return page
}

func pdfText(page *strings.Builder, x, y float64, size int, font, color, text string) {
	fmt.Fprintf(page, "%s rg BT /%s %d Tf 1 0 0 1 %.1f %.1f Tm (%s) Tj ET\n",
		color, font, size, x, y, pdfEscape(text))
}

func wrapPDFText(text string, width, fontSize float64) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return []string{""}
	}
	var lines []string
	var line strings.Builder
	lineWidth := 0.0
	for _, word := range words {
		wordWidth := float64(len([]rune(word))) * fontSize * 0.52
		if line.Len() > 0 && lineWidth+fontSize*0.28+wordWidth > width {
			lines = append(lines, line.String())
			line.Reset()
			lineWidth = 0
		}
		if line.Len() > 0 {
			line.WriteByte(' ')
			lineWidth += fontSize * 0.28
		}
		line.WriteString(word)
		lineWidth += wordWidth
	}
	lines = append(lines, line.String())
	return lines
}

func assemblePDF(pages []string) []byte {
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>",
	}
	var kids strings.Builder
	for index, page := range pages {
		pageObjectID := 5 + index*2
		contentObjectID := pageObjectID + 1
		fmt.Fprintf(&kids, "%d 0 R ", pageObjectID)
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>", contentObjectID),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len([]byte(page)), page),
		)
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), len(pages))

	var pdf strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = pdf.Len()
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets[1:] {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&pdf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(pdf.String())
}
