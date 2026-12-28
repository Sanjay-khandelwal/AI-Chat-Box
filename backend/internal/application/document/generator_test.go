package document

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"

	documentdomain "ai-chat-box/internal/domain/document"
	"ai-chat-box/internal/domain/llm"
	infrastructuredocument "ai-chat-box/internal/infrastructure/document"
)

type memoryGeneratedDocumentStore struct {
	ownerID        string
	conversationID string
	document       llm.GeneratedDocument
}

func (store *memoryGeneratedDocumentStore) Save(
	_ context.Context,
	ownerID string,
	conversationID string,
	document llm.GeneratedDocument,
) error {
	store.ownerID = ownerID
	store.conversationID = conversationID
	store.document = document
	return nil
}

func (store *memoryGeneratedDocumentStore) Get(
	_ context.Context,
	ownerID, id string,
) (llm.GeneratedDocument, error) {
	if ownerID != store.ownerID || id != store.document.ID {
		return llm.GeneratedDocument{}, llm.ErrGeneratedDocumentNotFound
	}
	return store.document, nil
}

func TestGenerateDocumentToolPersistsDownloadForOwner(t *testing.T) {
	store := &memoryGeneratedDocumentStore{}
	generator, err := NewGenerator(store)
	if err != nil {
		t.Fatalf("NewGenerator() error = %v", err)
	}

	result, err := generator.CallToolInConversation(
		context.Background(),
		"user-123",
		"conversation-123",
		generateDocumentToolName,
		json.RawMessage(`{"title":"Project Report","content":"# Summary\n\nStatus: complete for 8–10 weeks; learner’s guide…\n\n#attachment:Pasted Image","format":"pdf","style":"technical"}`),
	)
	if err != nil {
		t.Fatalf("CallTool() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("CallTool() returned tool error: %s", result.Response)
	}

	var payload struct {
		DocumentURL    string `json:"documentUrl"`
		ConversationID string `json:"conversationId"`
		Name           string `json:"name"`
		Format         string `json:"format"`
	}
	if err := json.Unmarshal(result.Response, &payload); err != nil {
		t.Fatalf("decode tool response: %v", err)
	}
	if payload.DocumentURL != "/documents/"+store.document.ID ||
		payload.ConversationID != "conversation-123" ||
		payload.Name != "project-report.pdf" || payload.Format != "pdf" {
		t.Fatalf("tool response = %+v", payload)
	}
	if store.ownerID != "user-123" || store.conversationID != "conversation-123" ||
		store.document.ConversationID != store.conversationID || len(store.document.Data) == 0 {
		t.Fatalf("stored owner/conversation/document = %q/%q/%+v", store.ownerID, store.conversationID, store.document)
	}

	download, err := generator.Document(context.Background(), "user-123", store.document.ID)
	if err != nil {
		t.Fatalf("Document() error = %v", err)
	}
	if string(download.Data[:5]) != "%PDF-" {
		t.Fatalf("stored document does not have a PDF header: %q", download.Data[:5])
	}
	technicalTheme, err := chooseDocumentTheme("technical", "Project Report", "")
	if err != nil || !strings.Contains(string(download.Data), technicalTheme.pdfAccent+" RG") {
		t.Fatalf("tool-selected PDF theme was not applied: theme=%+v err=%v", technicalTheme, err)
	}
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: "project-report.pdf", Content: download.Data,
	})
	if err != nil || len(excerpts) == 0 {
		t.Fatalf("generated PDF could not be opened: excerpts=%+v err=%v", excerpts, err)
	}
	if len(excerpts) != 2 {
		t.Fatalf("generated PDF pages = %d, want cover plus body", len(excerpts))
	}
	if !strings.Contains(excerpts[0].Text, "DOCUMENT OVERVIEW") ||
		!strings.Contains(string(download.Data), " re B") ||
		strings.Contains(excerpts[1].Text, "#attachment") {
		t.Fatal("generated PDF is missing its styled cover panel or contains an internal attachment marker")
	}
	if !strings.Contains(excerpts[0].Text, "Project Report") ||
		!strings.Contains(excerpts[1].Text, "Summary") ||
		!strings.Contains(excerpts[1].Text, "Status") ||
		!strings.Contains(excerpts[1].Text, "8–10") ||
		!strings.Contains(excerpts[1].Text, "learner’s") {
		t.Fatalf("generated PDF is missing cover or formatted body text: %+v", excerpts)
	}
	if _, err := generator.Document(context.Background(), "another-user", store.document.ID); err != llm.ErrGeneratedDocumentNotFound {
		t.Fatalf("Document() for another owner error = %v, want not found", err)
	}
}

func TestBuildDOCXIncludesStyledCoverAndSectionHeadings(t *testing.T) {
	content := "# Executive Summary\n\nA brief overview.\n\n## Steps\n\n1. Review the requirements.\n2. Complete the work.\n\n## Workflow\n\n```mermaid\nflowchart TD\nA[Request] --> B[Generate report]\nB --> C[Download]\n```"
	data, err := buildDOCX("Project Plan", content)
	if err != nil {
		t.Fatalf("buildDOCX() error = %v", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open generated DOCX: %v", err)
	}
	files := make(map[string]string, len(archive.File))
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatalf("open DOCX entry %q: %v", entry.Name, err)
		}
		body, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read DOCX entry %q: read=%v close=%v", entry.Name, readErr, closeErr)
		}
		files[entry.Name] = string(body)
	}
	if !strings.Contains(files["word/document.xml"], `w:val="CoverPanelTitle"`) ||
		!strings.Contains(files["word/document.xml"], `w:val="Heading1"`) ||
		!strings.Contains(files["word/document.xml"], `w:type="page"`) ||
		!strings.Contains(files["word/document.xml"], `<w:tbl>`) ||
		!strings.Contains(files["word/document.xml"], "Generate report") ||
		!strings.Contains(files["word/styles.xml"], `w:color w:val="173B5E"`) {
		t.Fatal("generated DOCX is missing cover, section styles, or a rendered flowchart")
	}
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: "project-plan.docx", Content: data,
	})
	if err != nil || len(excerpts) != 1 ||
		!strings.Contains(excerpts[0].Text, "Review the requirements") ||
		!strings.Contains(excerpts[0].Text, "Download") {
		t.Fatalf("generated DOCX could not be read: excerpts=%+v err=%v", excerpts, err)
	}
}

func TestBuildPDFRendersFlowchartWithSelectedTheme(t *testing.T) {
	content := "# Workflow\n\n```mermaid\nflowchart TD\nA[Request] --> B[Generate report]\nB --> C[Download]\n```"
	theme, err := chooseDocumentTheme("technical", "Workflow", content)
	if err != nil {
		t.Fatalf("chooseDocumentTheme() error = %v", err)
	}
	data := buildPDFWithTheme("Workflow", content, theme)
	if !strings.Contains(string(data), theme.pdfAccent+" RG") ||
		!strings.Contains(string(data), " re B") {
		t.Fatal("generated PDF is missing the selected theme or vector flowchart boxes")
	}
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: "workflow.pdf", Content: data,
	})
	if err != nil || len(excerpts) != 2 {
		t.Fatalf("generated workflow PDF could not be read: pages=%d err=%v", len(excerpts), err)
	}
	for _, label := range []string{"Request", "Generate report", "Download"} {
		if !strings.Contains(excerpts[1].Text, label) {
			t.Errorf("generated PDF flowchart is missing %q: %s", label, excerpts[1].Text)
		}
	}
	if strings.Contains(excerpts[1].Text, "flowchart TD") {
		t.Fatal("Mermaid source was printed instead of rendered as a diagram")
	}
}

func TestDocumentStyleAppliesToDOCXThemeAndAutoSelects(t *testing.T) {
	theme, err := chooseDocumentTheme("editorial", "Learning Guide", "# Learning Guide\n\nA helpful guide.")
	if err != nil {
		t.Fatalf("chooseDocumentTheme() error = %v", err)
	}
	data, err := buildDOCXWithTheme("Learning Guide", "# Overview\n\nA helpful guide.", false, theme)
	if err != nil {
		t.Fatalf("buildDOCXWithTheme() error = %v", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open generated themed DOCX: %v", err)
	}
	for _, entry := range archive.File {
		if entry.Name != "word/styles.xml" {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			t.Fatalf("open DOCX styles: %v", err)
		}
		styles, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read DOCX styles: read=%v close=%v", readErr, closeErr)
		}
		if !strings.Contains(string(styles), theme.accentHex) {
			t.Fatalf("DOCX theme is missing editorial accent %s", theme.accentHex)
		}
	}
	autoTheme, err := chooseDocumentTheme("auto", "Architecture Overview", "An engineering architecture reference.")
	if err != nil || autoTheme.accentHex != "0F766E" {
		t.Fatalf("auto-selected theme = %+v, error = %v; want technical", autoTheme, err)
	}
}

func TestUnsupportedBranchedMermaidIsNotMisrenderedAsLinearFlow(t *testing.T) {
	blocks := parseDocumentBlocks("```mermaid\nflowchart TD\nA[Request] --> B[Approve]\nA --> C[Reject]\n```")
	if len(blocks) != 1 || blocks[0].kind == "diagram" {
		t.Fatalf("branched Mermaid diagram was rendered as a linear flow: %+v", blocks)
	}
}

func TestBuildPDFPaginatesLongReport(t *testing.T) {
	content := "# Details\n\n" + strings.Repeat("report content with enough words to wrap across each page ", 180)
	data := buildPDF("Long Report", content)
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: "long-report.pdf", Content: data,
	})
	if err != nil {
		t.Fatalf("parse generated multipage PDF: %v", err)
	}
	if len(excerpts) < 3 {
		t.Fatalf("generated PDF pages = %d, want cover and multiple body pages", len(excerpts))
	}
}

func TestGenerateResumeDocumentUsesATSLayoutPDF(t *testing.T) {
	store := &memoryGeneratedDocumentStore{}
	generator, err := NewGenerator(store)
	if err != nil {
		t.Fatalf("NewGenerator() error = %v", err)
	}
	result, err := generator.CallToolInConversation(
		context.Background(),
		"user-123",
		"conversation-123",
		generateDocumentToolName,
		json.RawMessage(`{"title":"Jordan Rivera Resume","content":"# Jordan Rivera\n\njordan@example.com | Seattle, WA [D2] | linkedin.com/in/jordanrivera\n\n## Professional Summary\n\nSoftware engineer with experience improving reliable services [D1].\n\n## Experience\n\n### Software Engineer | Example Co. | 2021–Present\n\n- Improved service reliability through measured engineering changes [D2].\n\n## Skills\n\nGo, distributed systems, PostgreSQL","format":"pdf","documentType":"resume"}`),
	)
	if err != nil || result.IsError {
		t.Fatalf("CallToolInConversation() = result %s, error %v", result.Response, err)
	}
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: store.document.Name, Content: store.document.Data,
	})
	if err != nil || len(excerpts) != 1 {
		t.Fatalf("resume PDF pages = %d, error = %v; want one page", len(excerpts), err)
	}
	for _, expected := range []string{"Jordan Rivera", "jordan@example.com", "PROFESSIONAL SUMMARY", "EXPERIENCE", "distributed systems"} {
		if !strings.Contains(excerpts[0].Text, expected) {
			t.Errorf("resume PDF text missing %q: %s", expected, excerpts[0].Text)
		}
	}
	if strings.Contains(excerpts[0].Text, "[D1]") || strings.Contains(excerpts[0].Text, "[D2]") {
		t.Fatalf("resume PDF contains internal source citations: %s", excerpts[0].Text)
	}
	if strings.Contains(excerpts[0].Text, "GENERATED DOCUMENT") {
		t.Fatal("resume PDF unexpectedly contains a generic document cover")
	}
}

func TestBuildResumeDOCXUsesSingleColumnResumeStyles(t *testing.T) {
	content := "# Jordan Rivera\n\njordan@example.com | Seattle, WA\n\n## Experience\n\n### Software Engineer | Example Co.\n\n- Improved service reliability.\n\n## Education\n\nB.S. Computer Science"
	data, err := buildResumeDOCX("Jordan Rivera Resume", content)
	if err != nil {
		t.Fatalf("buildResumeDOCX() error = %v", err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open generated resume DOCX: %v", err)
	}
	files := make(map[string]string, len(archive.File))
	for _, entry := range archive.File {
		file, err := entry.Open()
		if err != nil {
			t.Fatalf("open DOCX entry %q: %v", entry.Name, err)
		}
		body, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read DOCX entry %q: read=%v close=%v", entry.Name, readErr, closeErr)
		}
		files[entry.Name] = string(body)
	}
	documentXML := files["word/document.xml"]
	for _, expected := range []string{`w:val="ResumeName"`, `w:val="ResumeContact"`, `w:val="ResumeSection"`, `w:val="ResumeRole"`, `w:val="ResumeBullet"`} {
		if !strings.Contains(documentXML, expected) {
			t.Errorf("resume DOCX missing style reference %q", expected)
		}
	}
	if strings.Contains(documentXML, `w:type="page"`) || strings.Contains(documentXML, "Prepared ") {
		t.Fatal("resume DOCX unexpectedly contains a generic document cover")
	}
	decoder := xml.NewDecoder(strings.NewReader(files["word/styles.xml"]))
	for {
		if _, err := decoder.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("resume DOCX styles XML is malformed: %v", err)
		}
	}
	excerpts, err := infrastructuredocument.NewExtractor().Extract(context.Background(), documentdomain.Upload{
		Name: "jordan-rivera-resume.docx", Content: data,
	})
	if err != nil || len(excerpts) != 1 || !strings.Contains(excerpts[0].Text, "Software Engineer") {
		t.Fatalf("generated resume DOCX could not be read: excerpts=%+v err=%v", excerpts, err)
	}
	if !strings.Contains(files["word/styles.xml"], `w:spacing w:before="300" w:after="160"`) {
		t.Fatal("resume DOCX section headings do not leave enough space around dividers")
	}
}

func TestResumePDFLeavesSpaceBetweenSectionRuleAndBody(t *testing.T) {
	content := "# Casey Rivera\n\ncasey@example.com | Austin, TX\n\n## Professional Summary\n\nSummary body text."
	pdf := string(buildResumePDF("Casey Rivera Resume", content))
	findY := func(pattern string) float64 {
		t.Helper()
		match := regexp.MustCompile(pattern).FindStringSubmatch(pdf)
		if len(match) != 2 {
			t.Fatalf("PDF output did not match %q", pattern)
		}
		y, err := strconv.ParseFloat(match[1], 64)
		if err != nil {
			t.Fatalf("parse PDF text position %q: %v", match[1], err)
		}
		return y
	}
	headingY := findY(`/F2 11 Tf 1 0 0 1 50\.0 ([0-9.]+) Tm \(PROFESSIONAL SUMMARY\) Tj ET`)
	ruleY := findY(`0\.78 0\.84 0\.89 RG 0\.6 w 50 ([0-9.]+) m 545 [0-9.]+ l S`)
	bodyY := findY(`/F1 10 Tf 1 0 0 1 50\.0 ([0-9.]+) Tm \(Summary body text\.\) Tj ET`)
	if headingY-ruleY < 4 || ruleY-bodyY < 20 {
		t.Fatalf("resume section spacing is too tight: heading=%v rule=%v body=%v", headingY, ruleY, bodyY)
	}
}
