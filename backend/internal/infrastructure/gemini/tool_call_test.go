package gemini

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-chat-box/internal/domain/llm"
)

type fakeToolProvider struct {
	calledName     string
	calledArgs     json.RawMessage
	callCount      int
	tools          []llm.Tool
	response       json.RawMessage
	conversationID string
}

func (provider *fakeToolProvider) CallToolInConversation(
	ctx context.Context,
	userID, conversationID, name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	provider.conversationID = conversationID
	return provider.CallTool(ctx, userID, name, arguments)
}

func (provider *fakeToolProvider) ListTools(context.Context, string) ([]llm.Tool, error) {
	if len(provider.tools) > 0 {
		return provider.tools, nil
	}
	return []llm.Tool{{
		Name:        "list_tables",
		Description: "List tables in a PostgreSQL schema.",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"schema":{"type":"string"},"filter":{"type":"object","additionalProperties":false,"properties":{"name":{"type":"string"}}}}}`),
	}}, nil
}

func (provider *fakeToolProvider) CallTool(
	_ context.Context,
	_ string,
	name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	provider.calledName = name
	provider.calledArgs = append(json.RawMessage(nil), arguments...)
	provider.callCount++
	if len(provider.response) > 0 {
		return llm.ToolResult{Response: provider.response}, nil
	}
	return llm.ToolResult{
		Response: json.RawMessage(`{"tables":["customers"]}`),
	}, nil
}

func TestRespondInvokesPostgresMCPFunctionAndContinuesGeneration(t *testing.T) {
	var requestCount int
	var continuation map[string]any
	var budgetInput, budgetOutput int64
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode Gemini request: %v", err)
		}

		assertNoAdditionalProperties(t, payload)

		if strings.HasSuffix(request.URL.Path, ":countTokens") {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"totalTokens":50}`))
			return
		}
		requestCount++
		writer.Header().Set("Content-Type", "application/json")
		if requestCount == 1 {
			_, _ = writer.Write([]byte(`{
				"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"list_tables","args":{"schema":"public"}},"thoughtSignature":"test-thought-signature"}]}}],
				"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":5}
			}`))
			return
		}
		continuation = payload
		_, _ = writer.Write([]byte(`{
			"candidates":[{"content":{"role":"model","parts":[{"text":"The database contains a customers table."}]}}],
			"usageMetadata":{"promptTokenCount":30,"candidatesTokenCount":10}
		}`))
	}))
	defer server.Close()

	provider := &fakeToolProvider{}
	client := NewGeminiClientWithToolProvider("test-key", "test-model", time.Second, "", provider)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	response, err := client.Respond(context.Background(), llm.Prompt{
		Text:      "What tables are available?",
		MCPUserID: "user-123",
		EnsureUsageBudget: func(_ context.Context, inputTokens, outputTokens int64) error {
			budgetInput = inputTokens
			budgetOutput = outputTokens
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Respond() error = %v", err)
	}
	if response.Text != "The database contains a customers table." {
		t.Fatalf("response text = %q", response.Text)
	}
	if response.Usage.InputTokens != 50 || response.Usage.OutputTokens != 15 {
		t.Fatalf("usage = %+v, want summed tool-round usage", response.Usage)
	}
	if requestCount != 2 {
		t.Fatalf("Gemini request count = %d, want 2", requestCount)
	}
	if budgetInput != 70 || budgetOutput != 8197 {
		t.Fatalf("extended budget = input %d, output %d; want 70 and 8197", budgetInput, budgetOutput)
	}
	if provider.calledName != "list_tables" || string(provider.calledArgs) != `{"schema":"public"}` {
		t.Fatalf("tool call = %q %s", provider.calledName, provider.calledArgs)
	}

	tools, ok := continuation["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatal("Gemini request did not include the MCP function declarations")
	}
	contents, ok := continuation["contents"].([]any)
	if !ok || len(contents) != 3 {
		t.Fatalf("Gemini continuation contents = %#v, want user, function call, and function response", continuation["contents"])
	}
	modelContent, ok := contents[1].(map[string]any)
	if !ok {
		t.Fatalf("model tool-call content = %#v", contents[1])
	}
	modelParts, ok := modelContent["parts"].([]any)
	if !ok || len(modelParts) != 1 {
		t.Fatalf("model tool-call parts = %#v", modelContent["parts"])
	}
	modelPart, ok := modelParts[0].(map[string]any)
	if !ok || modelPart["thoughtSignature"] != "test-thought-signature" {
		t.Fatalf("continuation did not preserve thoughtSignature: %#v", modelParts[0])
	}
	lastContent, ok := contents[2].(map[string]any)
	if !ok || lastContent["role"] != "user" {
		t.Fatalf("tool response content = %#v, want user role", contents[2])
	}
	parts, ok := lastContent["parts"].([]any)
	if !ok || len(parts) != 1 {
		t.Fatalf("tool response parts = %#v", lastContent["parts"])
	}
	part, ok := parts[0].(map[string]any)
	if !ok || part["functionResponse"] == nil {
		t.Fatalf("tool response part = %#v", parts[0])
	}
}

func TestRespondInvokesDocumentToolAndReturnsDocumentCard(t *testing.T) {
	var requestCount int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requestCount++
		writer.Header().Set("Content-Type", "application/json")
		if requestCount == 1 {
			_, _ = writer.Write([]byte(`{
				"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"generate_document","args":{"title":"Project Report","content":"# Summary\n\nGemini created this report.","format":"pdf"}}}]}}],
				"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":5}
			}`))
			return
		}
		_, _ = writer.Write([]byte(`{
			"candidates":[{"content":{"role":"model","parts":[{"text":"[Download project-report.pdf](/documents/test-document-id)"}]}}],
			"usageMetadata":{"promptTokenCount":30,"candidatesTokenCount":10}
		}`))
	}))
	defer server.Close()

	documentProvider := &fakeToolProvider{
		tools: []llm.Tool{{
			Name:        "generate_document",
			Description: "Create a downloadable document.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"},"content":{"type":"string"},"format":{"type":"string"}},"required":["title","content","format"]}`),
		}},
		response: json.RawMessage(`{"documentUrl":"/documents/test-document-id","conversationId":"conversation-123","name":"project-report.pdf","format":"pdf"}`),
	}
	client := NewGeminiClientWithDocumentTool(
		"test-key",
		"test-model",
		time.Second,
		"",
		nil,
		nil,
		documentProvider,
	)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	var generationStatus string
	response, err := client.Respond(context.Background(), llm.Prompt{
		Text:                   "Generate a PDF project report",
		DocumentUserID:         "user-123",
		DocumentConversationID: "conversation-123",
		OnStatus: func(status string) error {
			generationStatus = status
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Respond() error = %v", err)
	}
	if documentProvider.calledName != "generate_document" {
		t.Fatalf("tool call = %q, want generate_document", documentProvider.calledName)
	}
	if documentProvider.conversationID != "conversation-123" {
		t.Fatalf("document conversation ID = %q", documentProvider.conversationID)
	}
	if generationStatus != "Generating document: Project Report.pdf" {
		t.Fatalf("document generation status = %q", generationStatus)
	}
	if len(response.Documents) != 1 {
		t.Fatalf("generated documents = %d, want 1", len(response.Documents))
	}
	if response.Documents[0].ID != "test-document-id" ||
		response.Documents[0].ConversationID != "conversation-123" ||
		response.Documents[0].Name != "project-report.pdf" ||
		response.Documents[0].Format != "pdf" {
		t.Fatalf("generated document = %+v", response.Documents[0])
	}
}

func TestRespondInvokesImageToolAndContinuesGeneration(t *testing.T) {
	var requestCount int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requestCount++
		writer.Header().Set("Content-Type", "application/json")
		if requestCount == 1 {
			_, _ = writer.Write([]byte(`{
				"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"generate_image","args":{"prompt":"A blue mountain at sunrise"}}}]}}],
				"usageMetadata":{"promptTokenCount":20,"candidatesTokenCount":5}
			}`))
			return
		}
		_, _ = writer.Write([]byte(`{
			"candidates":[{"content":{"role":"model","parts":[{"text":"![Generated image](/images/image-123)"}]}}],
			"usageMetadata":{"promptTokenCount":30,"candidatesTokenCount":10}
		}`))
	}))
	defer server.Close()

	imageProvider := &fakeToolProvider{tools: []llm.Tool{{
		Name:        "generate_image",
		Description: "Generate an image.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"prompt":{"type":"string"}},"required":["prompt"]}`),
	}}}
	client := NewGeminiClientWithImageTool(
		"test-key",
		"test-model",
		time.Second,
		"",
		nil,
		imageProvider,
	)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	response, err := client.Respond(context.Background(), llm.Prompt{
		Text:        "/image A blue mountain at sunrise",
		ImageUserID: "user-123",
	})
	if err != nil {
		t.Fatalf("Respond() error = %v", err)
	}
	if response.Text != "![Generated image](/images/image-123)" {
		t.Fatalf("response text = %q", response.Text)
	}
	if imageProvider.calledName != "generate_image" ||
		string(imageProvider.calledArgs) != `{"prompt":"A blue mountain at sunrise"}` {
		t.Fatalf("image tool call = %q %s", imageProvider.calledName, imageProvider.calledArgs)
	}
}

func TestCountPromptTokensRemovesUnsupportedMCPToolSchemaFields(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode Gemini token count request: %v", err)
		}
		assertNoAdditionalProperties(t, payload)
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"totalTokens":10}`))
	}))
	defer server.Close()

	client := NewGeminiClientWithToolProvider(
		"test-key",
		"test-model",
		time.Second,
		"",
		&fakeToolProvider{},
	)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	count, err := client.CountPromptTokens(context.Background(), llm.Prompt{
		Text:      "List the tables",
		MCPUserID: "user-123",
	})
	if err != nil {
		t.Fatalf("CountPromptTokens() error = %v", err)
	}
	if count != 10 {
		t.Fatalf("token count = %d, want 10", count)
	}
}

func TestCountPromptTokensAcceptsGoogleSheetsCellValueSchema(t *testing.T) {
	toolProvider := &fakeToolProvider{tools: []llm.Tool{{
		Name: "update_sheet_cells",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"values":{
					"type":"array",
					"items":{"type":"array","items":{"anyOf":[
						{"type":"string"},{"type":"number"},{"type":"boolean"},{"type":"null"}
					]}}
				}
			}
		}`),
	}}}
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload struct {
			GenerateContentRequest struct {
				Tools []struct {
					FunctionDeclarations []struct {
						Parameters struct {
							Properties map[string]json.RawMessage `json:"properties"`
						} `json:"parameters"`
					} `json:"functionDeclarations"`
				} `json:"tools"`
			} `json:"generateContentRequest"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decode Gemini token count request: %v", err)
		}
		if len(payload.GenerateContentRequest.Tools) != 1 ||
			len(payload.GenerateContentRequest.Tools[0].FunctionDeclarations) != 1 {
			t.Fatalf("Gemini tool declarations = %+v, want one declaration", payload.GenerateContentRequest.Tools)
		}
		var valuesSchema struct {
			Items struct {
				Items struct {
					AnyOf []struct {
						Type string `json:"type"`
					} `json:"anyOf"`
				} `json:"items"`
			} `json:"items"`
		}
		properties := payload.GenerateContentRequest.Tools[0].FunctionDeclarations[0].Parameters.Properties
		if err := json.Unmarshal(properties["values"], &valuesSchema); err != nil {
			t.Errorf("decode Gemini cell value schema: %v", err)
		}
		gotTypes := make(map[string]bool, len(valuesSchema.Items.Items.AnyOf))
		for _, option := range valuesSchema.Items.Items.AnyOf {
			gotTypes[option.Type] = true
		}
		for _, typeName := range []string{"string", "number", "boolean", "null"} {
			if !gotTypes[typeName] {
				t.Errorf("Gemini cell union omits %q", typeName)
			}
		}

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"totalTokens":10}`))
	}))
	defer server.Close()

	client := NewGeminiClientWithToolProvider(
		"test-key",
		"test-model",
		time.Second,
		"",
		toolProvider,
	)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	count, err := client.CountPromptTokens(context.Background(), llm.Prompt{
		Text:      "Update spreadsheet cells",
		MCPUserID: "user-123",
	})
	if err != nil {
		t.Fatalf("CountPromptTokens() error = %v", err)
	}
	if count != 10 {
		t.Fatalf("token count = %d, want 10", count)
	}
}

func TestGoogleSheetsWriteRequiresExactConfirmation(t *testing.T) {
	prompt := llm.Prompt{
		MCPWriteConfirmedTool: "update_sheet_cells",
		MCPWriteConfirmedArgs: json.RawMessage(`{"spreadsheet_id":"sheet-1","range":"A1","values":[["approved"]]}`),
	}
	matchingArguments := json.RawMessage(`{"values":[["approved"]],"range":"A1","spreadsheet_id":"sheet-1"}`)
	if !googleSheetsWriteApproved(prompt, "update_sheet_cells", matchingArguments) {
		t.Fatal("googleSheetsWriteApproved() rejected the exact confirmed operation")
	}
	if googleSheetsWriteApproved(prompt, "append_sheet_rows", matchingArguments) {
		t.Fatal("googleSheetsWriteApproved() accepted a different tool")
	}
	if googleSheetsWriteApproved(prompt, "update_sheet_cells", json.RawMessage(`{"spreadsheet_id":"sheet-2"}`)) {
		t.Fatal("googleSheetsWriteApproved() accepted different arguments")
	}
	if googleSheetsWriteApproved(llm.Prompt{}, "update_sheet_cells", matchingArguments) {
		t.Fatal("googleSheetsWriteApproved() accepted a write without confirmation")
	}
}

func TestRespondBlocksGoogleSheetsWriteUntilConfirmed(t *testing.T) {
	const arguments = `{"spreadsheet_id":"sheet-1","sheet_name":"Sheet1","range":"A1","values":[["approved"]]}`
	toolProvider := &fakeToolProvider{tools: []llm.Tool{{
		Name:        "update_sheet_cells",
		Description: "Update selected spreadsheet cells.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"spreadsheet_id":{"type":"string"}}}`),
	}}}
	var generationRequests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		generationRequests++
		writer.Header().Set("Content-Type", "application/json")
		if generationRequests == 1 {
			_, _ = writer.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"update_sheet_cells","args":` + arguments + `}}]}}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"The cells were updated."}]}}]}`))
	}))
	defer server.Close()

	client := NewGeminiClientWithToolProvider("test-key", "test-model", time.Second, "", toolProvider)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()
	prompt := llm.Prompt{Text: "Set the status to approved.", MCPUserID: "user-1"}
	response, err := client.Respond(context.Background(), prompt)
	if err != nil {
		t.Fatalf("Respond() unconfirmed error = %v", err)
	}
	if toolProvider.callCount != 0 || !strings.Contains(response.Text, "Pending Google Sheets change:") {
		t.Fatalf("unconfirmed write result = %q; MCP calls=%d", response.Text, toolProvider.callCount)
	}

	generationRequests = 0
	prompt.MCPWriteConfirmedTool = "update_sheet_cells"
	prompt.MCPWriteConfirmedArgs = json.RawMessage(arguments)
	response, err = client.Respond(context.Background(), prompt)
	if err != nil {
		t.Fatalf("Respond() confirmed error = %v", err)
	}
	if toolProvider.callCount != 1 || response.Text != "The cells were updated." {
		t.Fatalf("confirmed response = %q; MCP calls=%d", response.Text, toolProvider.callCount)
	}
}

func TestRespondAllowsMoreThanPreviousPostgresMCPToolLimits(t *testing.T) {
	const callsPerRound = 4
	const toolRounds = 5

	var generationRequests int
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		generationRequests++
		writer.Header().Set("Content-Type", "application/json")
		if generationRequests <= toolRounds {
			parts := make([]string, callsPerRound)
			for index := range parts {
				parts[index] = `{"functionCall":{"name":"list_tables","args":{"schema":"public"}},"thoughtSignature":"test-signature"}`
			}
			_, _ = writer.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[` +
				strings.Join(parts, ",") +
				`]}}]}`))
			return
		}
		_, _ = writer.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"Done"}]}}]}`))
	}))
	defer server.Close()

	provider := &fakeToolProvider{}
	client := NewGeminiClientWithToolProvider("test-key", "test-model", time.Second, "", provider)
	client.endpoint = server.URL + "/models/test-model:generateContent"
	client.httpClient = server.Client()

	response, err := client.Respond(context.Background(), llm.Prompt{
		Text:      "Inspect the database",
		MCPUserID: "user-123",
	})
	if err != nil {
		t.Fatalf("Respond() error = %v", err)
	}
	if response.Text != "Done" {
		t.Fatalf("response text = %q, want Done", response.Text)
	}
	if provider.callCount != callsPerRound*toolRounds {
		t.Fatalf("MCP calls = %d, want %d", provider.callCount, callsPerRound*toolRounds)
	}
	if generationRequests != toolRounds+1 {
		t.Fatalf("Gemini generation requests = %d, want %d", generationRequests, toolRounds+1)
	}
}

func assertNoAdditionalProperties(t *testing.T, value any) {
	t.Helper()
	switch value := value.(type) {
	case map[string]any:
		if _, exists := value["additionalProperties"]; exists {
			t.Error("Gemini request schema contains unsupported additionalProperties")
		}
		for _, child := range value {
			assertNoAdditionalProperties(t, child)
		}
	case []any:
		for _, child := range value {
			assertNoAdditionalProperties(t, child)
		}
	}
}
