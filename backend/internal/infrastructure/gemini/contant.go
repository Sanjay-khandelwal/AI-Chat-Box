package gemini

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"ai-chat-box/internal/domain/llm"
	usagedomain "ai-chat-box/internal/domain/usage"
)

const maxGeminiResponseBytes = 1 << 20
const maxGeminiErrorBytes = 4 << 10
const maxGeminiToolRounds = 8
const maxGeminiToolCalls = 32

var _ llm.Responder = (*GeminiClient)(nil)
var _ llm.Streamer = (*GeminiClient)(nil)

func (client *GeminiClient) Respond(ctx context.Context, prompt llm.Prompt) (llm.Response, error) {
	tools, err := client.toolsForPrompt(ctx, prompt)
	if err != nil {
		return llm.Response{}, err
	}

	contents := promptContents(prompt)
	allowedTools := make(map[string]struct{}, len(tools))
	for _, tool := range tools {
		allowedTools[tool.Name] = struct{}{}
	}
	var inputTokens, outputTokens int64
	totalToolCalls := 0
	executedGoogleSheetsWrites := 0
	var documents []llm.GeneratedDocument

	for round := 0; ; round++ {
		result, err := client.generateContent(ctx, prompt, contents, tools)
		if err != nil {
			return responseWithUsage(inputTokens, outputTokens), err
		}
		inputTokens += result.UsageMetadata.PromptTokenCount
		outputTokens += result.UsageMetadata.CandidatesTokenCount
		if len(result.Candidates) == 0 {
			return responseWithUsage(inputTokens, outputTokens), errors.New("Gemini returned no candidates")
		}

		modelContent := result.Candidates[0].Content
		calls := functionCalls(modelContent)
		if len(calls) == 0 {
			reply := generatedText(result)
			if strings.TrimSpace(reply) == "" {
				return responseWithUsage(inputTokens, outputTokens), errors.New("Gemini returned no generated text")
			}
			return llm.Response{
				Text:      reply,
				Documents: documents,
				Usage: llm.TokenUsage{
					InputTokens:  inputTokens,
					OutputTokens: outputTokens,
				},
			}, nil
		}
		if round >= maxGeminiToolRounds {
			return responseWithUsage(inputTokens, outputTokens), errors.New("Gemini exceeded the MCP tool-call limit")
		}
		if totalToolCalls+len(calls) > maxGeminiToolCalls {
			return responseWithUsage(inputTokens, outputTokens), errors.New("Gemini exceeded the MCP tool-call limit")
		}

		contents = append(contents, modelContent)
		toolResponses := make([]geminiPart, 0, len(calls))
		for _, call := range calls {
			totalToolCalls++
			if totalToolCalls > maxGeminiToolCalls {
				return responseWithUsage(inputTokens, outputTokens), errors.New("Gemini exceeded the MCP tool-call limit")
			}
			if _, allowed := allowedTools[call.Name]; !allowed {
				return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("Gemini requested an unlisted MCP tool %q", call.Name)
			}
			if isGoogleSheetsWriteTool(call.Name) {
				if executedGoogleSheetsWrites > 0 ||
					!googleSheetsWriteApproved(prompt, call.Name, call.Args) {
					message, err := googleSheetsConfirmationMessage(call.Name, call.Args)
					if err != nil {
						return responseWithUsage(inputTokens, outputTokens), err
					}
					return llm.Response{
						Text: message,
						Usage: llm.TokenUsage{
							InputTokens:  inputTokens,
							OutputTokens: outputTokens,
						},
					}, nil
				}
				executedGoogleSheetsWrites++
			}
			provider, providerUserID, ok := client.toolProviderForCall(ctx, prompt, call.Name)
			if !ok {
				return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("Gemini requested an unlisted tool %q", call.Name)
			}
			if call.Name == "generate_document" && prompt.OnStatus != nil {
				if err := prompt.OnStatus(documentGenerationStatus(call.Args)); err != nil {
					return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("report document generation status: %w", err)
				}
			}
			var toolResult llm.ToolResult
			if documentProvider, ok := provider.(llm.ConversationDocumentToolProvider); ok &&
				call.Name == "generate_document" {
				toolResult, err = documentProvider.CallToolInConversation(
					ctx,
					providerUserID,
					prompt.DocumentConversationID,
					call.Name,
					call.Args,
				)
			} else {
				toolResult, err = provider.CallTool(ctx, providerUserID, call.Name, call.Args)
			}
			if err != nil {
				return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("execute MCP tool %q: %w", call.Name, err)
			}

			response, err := functionResponsePayload(toolResult)
			if err != nil {
				return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("encode MCP tool response: %w", err)
			}
			if call.Name == "generate_document" {
				if document := generatedDocumentFromToolResponse(response); document.ID != "" {
					documents = append(documents, document)
				}
			}
			toolResponses = append(toolResponses, geminiPart{
				FunctionResponse: &geminiFunctionResponse{
					Name:     call.Name,
					Response: response,
				},
			})
		}
		contents = append(contents, geminiContent{Role: "user", Parts: toolResponses})
		if prompt.EnsureUsageBudget != nil {
			nextInputTokens, err := client.countTokensForContents(ctx, prompt, contents, tools)
			if err != nil {
				return responseWithUsage(inputTokens, outputTokens), fmt.Errorf("count Gemini tool continuation tokens: %w", err)
			}
			if err := prompt.EnsureUsageBudget(
				ctx,
				inputTokens+nextInputTokens,
				outputTokens+int64(usagedomain.MaxOutputTokens),
			); err != nil {
				return responseWithUsage(inputTokens, outputTokens), err
			}
		}
	}
}

func documentGenerationStatus(arguments json.RawMessage) string {
	var input struct {
		Title  string `json:"title"`
		Format string `json:"format"`
	}
	if err := json.Unmarshal(arguments, &input); err != nil {
		return "Generating document..."
	}
	title := strings.TrimSpace(input.Title)
	format := strings.ToLower(strings.TrimSpace(input.Format))
	if format == "markdown" {
		format = "md"
	}
	if title == "" {
		return "Generating document..."
	}
	if format != "" {
		return "Generating document: " + title + "." + format
	}
	return "Generating document: " + title
}

func (client *GeminiClient) Stream(
	ctx context.Context,
	prompt llm.Prompt,
	onChunk func(string) error,
) (llm.Response, error) {
	if onChunk == nil {
		return llm.Response{}, errors.New("Gemini stream callback is required")
	}
	if (prompt.MCPUserID != "" && client.toolProvider != nil) ||
		(prompt.ImageUserID != "" && client.imageToolProvider != nil) ||
		(prompt.DocumentUserID != "" && client.documentToolProvider != nil) {
		result, err := client.Respond(ctx, prompt)
		if err != nil {
			return llm.Response{}, err
		}
		if err := onChunk(result.Text); err != nil {
			return result, fmt.Errorf("deliver Gemini response chunk: %w", err)
		}
		return result, nil
	}

	streamURL := client.streamURL
	if streamURL == "" {
		streamURL = strings.TrimSuffix(client.endpoint, ":generateContent") + ":streamGenerateContent?alt=sse"
	}
	request, err := client.newRequest(ctx, streamURL, prompt)
	if err != nil {
		return llm.Response{}, err
	}
	request.Header.Set("Accept", "text/event-stream")

	response, err := client.httpClient.Do(request)
	if err != nil {
		return llm.Response{}, fmt.Errorf("send Gemini stream request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return llm.Response{}, readGeminiHTTPError(response)
	}

	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 64*1024), maxGeminiResponseBytes)
	var eventData strings.Builder
	var reply strings.Builder
	var outputTokens int64
	var inputTokens int64
	totalBytes := 0

	consumeEvent := func() error {
		data := strings.TrimSpace(eventData.String())
		eventData.Reset()
		if data == "" || data == "[DONE]" {
			return nil
		}

		var result geminiResponse
		if err := json.Unmarshal([]byte(data), &result); err != nil {
			return fmt.Errorf("decode Gemini stream event: %w", err)
		}
		text := generatedText(result)
		if result.UsageMetadata.PromptTokenCount > 0 {
			inputTokens = result.UsageMetadata.PromptTokenCount
		}
		if result.UsageMetadata.CandidatesTokenCount > 0 {
			outputTokens = result.UsageMetadata.CandidatesTokenCount
		}
		if text == "" {
			return nil
		}
		totalBytes += len(text)
		if totalBytes > maxGeminiResponseBytes {
			return errors.New("Gemini response exceeded the size limit")
		}
		reply.WriteString(text)
		if err := onChunk(text); err != nil {
			return fmt.Errorf("deliver Gemini response chunk: %w", err)
		}
		return nil
	}

	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return llm.Response{}, err
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if err := consumeEvent(); err != nil {
				return llm.Response{}, err
			}
			continue
		}
		if strings.HasPrefix(line, "data:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if eventData.Len()+len(value) > maxGeminiResponseBytes {
				return llm.Response{}, errors.New("Gemini stream event exceeded the size limit")
			}
			if eventData.Len() > 0 {
				eventData.WriteByte('\n')
			}
			eventData.WriteString(value)
		}
	}
	if err := scanner.Err(); err != nil {
		return llm.Response{}, fmt.Errorf("read Gemini stream: %w", err)
	}
	if err := consumeEvent(); err != nil {
		return llm.Response{}, err
	}
	if strings.TrimSpace(reply.String()) == "" {
		return llm.Response{}, errors.New("Gemini returned no generated text")
	}
	return llm.Response{
		Text: reply.String(),
		Usage: llm.TokenUsage{
			InputTokens:  inputTokens,
			OutputTokens: outputTokens,
		},
	}, nil
}

func responseWithUsage(inputTokens, outputTokens int64) llm.Response {
	return llm.Response{Usage: llm.TokenUsage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
	}}
}

func generatedDocumentFromToolResponse(response json.RawMessage) llm.GeneratedDocument {
	var payload struct {
		DocumentURL    string `json:"documentUrl"`
		ConversationID string `json:"conversationId"`
		Name           string `json:"name"`
		Format         string `json:"format"`
	}
	if err := json.Unmarshal(response, &payload); err != nil {
		return llm.GeneratedDocument{}
	}
	const prefix = "/documents/"
	if !strings.HasPrefix(payload.DocumentURL, prefix) {
		return llm.GeneratedDocument{}
	}
	id := strings.TrimPrefix(payload.DocumentURL, prefix)
	if id == "" {
		return llm.GeneratedDocument{}
	}
	return llm.GeneratedDocument{
		ID: id, ConversationID: payload.ConversationID,
		Name: payload.Name, Format: payload.Format,
	}
}

func (client *GeminiClient) newRequest(ctx context.Context, endpoint string, prompt llm.Prompt) (*http.Request, error) {
	payload := requestPayload(prompt)
	payload.GenerationConfig = &geminiGenerationConfig{
		MaxOutputTokens: usagedomain.MaxOutputTokens,
	}
	return client.newRequestWithPayload(ctx, endpoint, prompt, payload)
}

func (client *GeminiClient) newRequestWithPayload(
	ctx context.Context,
	endpoint string,
	prompt llm.Prompt,
	payload geminiRequest,
) (*http.Request, error) {
	payload.GenerationConfig = &geminiGenerationConfig{
		MaxOutputTokens: usagedomain.MaxOutputTokens,
	}
	if os.Getenv("RAG_DEBUG") == "true" {
		requestBody, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode Gemini request: %w", err)
		}
		historyBytes := 0
		for _, message := range prompt.History {
			historyBytes += len(message.Content)
		}
		sourceBytes := 0
		for _, source := range prompt.Sources {
			sourceBytes += len(source.Text)
		}
		fmt.Printf("[RAG DEBUG] Gemini API request: json_payload_bytes=%d prompt_text_bytes=%d system_instruction_bytes=%d history_messages=%d history_text_bytes=%d sources=%d source_text_bytes=%d\n",
			len(requestBody), len(prompt.Text), len(prompt.SystemInstruction), len(prompt.History),
			historyBytes, len(prompt.Sources), sourceBytes)
		fmt.Println("[RAG DEBUG] exact prompt text sent to Gemini:\n" + prompt.Text)
	}

	requestBody, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode Gemini request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return nil, fmt.Errorf("create Gemini request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)
	return request, nil
}

func (client *GeminiClient) generateContent(
	ctx context.Context,
	prompt llm.Prompt,
	contents []geminiContent,
	tools []llm.Tool,
) (geminiResponse, error) {
	payload := requestPayload(prompt)
	payload.Contents = contents
	payload.Tools = geminiTools(tools)
	request, err := client.newRequestWithPayload(ctx, client.endpoint, prompt, payload)
	if err != nil {
		return geminiResponse{}, err
	}
	response, err := client.httpClient.Do(request)
	if err != nil {
		return geminiResponse{}, fmt.Errorf("send Gemini request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return geminiResponse{}, readGeminiHTTPError(response)
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiResponseBytes+1))
	if err != nil {
		return geminiResponse{}, fmt.Errorf("read Gemini response: %w", err)
	}
	if len(responseBody) > maxGeminiResponseBytes {
		return geminiResponse{}, errors.New("Gemini response exceeded the size limit")
	}
	var result geminiResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return geminiResponse{}, fmt.Errorf("decode Gemini response: %w", err)
	}
	return result, nil
}

func (client *GeminiClient) toolsForPrompt(ctx context.Context, prompt llm.Prompt) ([]llm.Tool, error) {
	var tools []llm.Tool
	if prompt.MCPUserID != "" && client.toolProvider != nil {
		mcpTools, err := client.toolProvider.ListTools(ctx, prompt.MCPUserID)
		if err != nil {
			return nil, fmt.Errorf("load MCP tools: %w", err)
		}
		tools = append(tools, mcpTools...)
	}
	if prompt.ImageUserID != "" && client.imageToolProvider != nil {
		imageTools, err := client.imageToolProvider.ListTools(ctx, prompt.ImageUserID)
		if err != nil {
			return nil, fmt.Errorf("load image tools: %w", err)
		}
		tools = append(tools, imageTools...)
	}
	if prompt.DocumentUserID != "" && client.documentToolProvider != nil {
		documentTools, err := client.documentToolProvider.ListTools(ctx, prompt.DocumentUserID)
		if err != nil {
			return nil, fmt.Errorf("load document tools: %w", err)
		}
		tools = append(tools, documentTools...)
	}
	seen := make(map[string]struct{}, len(tools))
	for index := range tools {
		tool := &tools[index]
		if strings.TrimSpace(tool.Name) == "" || len(tool.InputSchema) == 0 || !json.Valid(tool.InputSchema) {
			return nil, errors.New("tool provider returned a tool with an invalid schema")
		}
		if _, exists := seen[tool.Name]; exists {
			return nil, fmt.Errorf("tool provider returned duplicate tool %q", tool.Name)
		}
		seen[tool.Name] = struct{}{}
		schema, err := normalizeGeminiSchema(tool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("normalize MCP tool %q schema for Gemini: %w", tool.Name, err)
		}
		tool.InputSchema = schema
	}
	return tools, nil
}

func (client *GeminiClient) toolProviderForCall(
	ctx context.Context,
	prompt llm.Prompt,
	toolName string,
) (llm.ToolProvider, string, bool) {
	if prompt.MCPUserID != "" && client.toolProvider != nil {
		tools, err := client.toolProvider.ListTools(ctx, prompt.MCPUserID)
		if err == nil {
			for _, tool := range tools {
				if tool.Name == toolName {
					return client.toolProvider, prompt.MCPUserID, true
				}
			}
		}
	}
	if prompt.ImageUserID != "" && client.imageToolProvider != nil {
		tools, err := client.imageToolProvider.ListTools(ctx, prompt.ImageUserID)
		if err == nil {
			for _, tool := range tools {
				if tool.Name == toolName {
					return client.imageToolProvider, prompt.ImageUserID, true
				}
			}
		}
	}
	if prompt.DocumentUserID != "" && client.documentToolProvider != nil {
		tools, err := client.documentToolProvider.ListTools(ctx, prompt.DocumentUserID)
		if err == nil {
			for _, tool := range tools {
				if tool.Name == toolName {
					return client.documentToolProvider, prompt.DocumentUserID, true
				}
			}
		}
	}
	return nil, "", false
}

func normalizeGeminiSchema(input json.RawMessage) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber()

	var schema any
	if err := decoder.Decode(&schema); err != nil {
		return nil, fmt.Errorf("decode JSON schema: %w", err)
	}
	if _, ok := schema.(map[string]any); !ok {
		return nil, errors.New("JSON schema must be an object")
	}
	removeUnsupportedGeminiSchemaFields(schema)

	normalized, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("encode normalized JSON schema: %w", err)
	}
	return normalized, nil
}

func removeUnsupportedGeminiSchemaFields(value any) {
	switch value := value.(type) {
	case map[string]any:
		delete(value, "additionalProperties")
		for key, child := range value {
			switch key {
			case "default", "example", "examples", "const", "enum":
				continue
			}
			removeUnsupportedGeminiSchemaFields(child)
		}
	case []any:
		for _, child := range value {
			removeUnsupportedGeminiSchemaFields(child)
		}
	}
}

func geminiTools(tools []llm.Tool) []geminiTool {
	if len(tools) == 0 {
		return nil
	}
	declarations := make([]geminiFunctionDeclaration, 0, len(tools))
	for _, tool := range tools {
		declarations = append(declarations, geminiFunctionDeclaration{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  tool.InputSchema,
		})
	}
	return []geminiTool{{FunctionDeclarations: declarations}}
}

func functionCalls(content geminiContent) []geminiFunctionCall {
	calls := make([]geminiFunctionCall, 0)
	for _, part := range content.Parts {
		if part.FunctionCall != nil {
			calls = append(calls, *part.FunctionCall)
		}
	}
	return calls
}

func functionResponsePayload(result llm.ToolResult) (json.RawMessage, error) {
	if len(result.Response) == 0 || !json.Valid(result.Response) {
		return nil, errors.New("MCP server returned an invalid tool response")
	}
	var response map[string]json.RawMessage
	if err := json.Unmarshal(result.Response, &response); err != nil || response == nil {
		response = map[string]json.RawMessage{"result": result.Response}
	}
	if result.IsError {
		response["isError"] = json.RawMessage("true")
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("encode MCP function response: %w", err)
	}
	return encoded, nil
}

func requestPayload(prompt llm.Prompt) geminiRequest {
	payload := geminiRequest{Contents: promptContents(prompt)}
	if prompt.SystemInstruction != "" {
		payload.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: prompt.SystemInstruction}},
		}
	}
	return payload
}

func promptContents(prompt llm.Prompt) []geminiContent {
	contents := make([]geminiContent, 0, len(prompt.History)+1)
	for _, message := range prompt.History {
		role := "user"
		if message.Role == llm.AssistantRole {
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: message.Content}},
		})
	}
	contents = append(contents, geminiContent{
		Role:  "user",
		Parts: []geminiPart{{Text: prompt.Text}},
	})
	return contents
}

func tokenCountPayload(model string, prompt llm.Prompt) geminiTokenCountRequest {
	payload := geminiTokenCountRequest{
		GenerateContentRequest: &geminiTokenCountGenerateContentRequest{
			Model:    model,
			Contents: promptContents(prompt),
		},
	}
	if prompt.SystemInstruction != "" {
		payload.GenerateContentRequest.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: prompt.SystemInstruction}},
		}
	}
	return payload
}

func (client *GeminiClient) CountPromptTokens(ctx context.Context, prompt llm.Prompt) (int64, error) {
	payload := tokenCountPayload(client.model, prompt)
	tools, err := client.toolsForPrompt(ctx, prompt)
	if err != nil {
		return 0, err
	}
	payload.GenerateContentRequest.Tools = geminiTools(tools)
	return client.countTokens(ctx, client.endpoint, payload)
}

func (client *GeminiClient) countTokensForContents(
	ctx context.Context,
	prompt llm.Prompt,
	contents []geminiContent,
	tools []llm.Tool,
) (int64, error) {
	payload := tokenCountPayload(client.model, prompt)
	payload.GenerateContentRequest.Contents = contents
	payload.GenerateContentRequest.Tools = geminiTools(tools)
	return client.countTokens(ctx, client.endpoint, payload)
}

func (client *GeminiClient) countTokens(
	ctx context.Context,
	modelEndpoint string,
	payload geminiTokenCountRequest,
) (int64, error) {
	requestBody, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("encode Gemini token count request: %w", err)
	}
	endpoint := strings.TrimSuffix(modelEndpoint, ":generateContent") + ":countTokens"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(requestBody))
	if err != nil {
		return 0, fmt.Errorf("create Gemini token count request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", client.apiKey)
	response, err := client.httpClient.Do(request)
	if err != nil {
		return 0, fmt.Errorf("send Gemini token count request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return 0, readGeminiHTTPError(response)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiResponseBytes+1))
	if err != nil {
		return 0, fmt.Errorf("read Gemini token count response: %w", err)
	}
	if len(body) > maxGeminiResponseBytes {
		return 0, errors.New("Gemini token count response exceeded the size limit")
	}
	var result geminiTokenCountResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, fmt.Errorf("decode Gemini token count response: %w", err)
	}
	if result.TotalTokens <= 0 {
		return 0, errors.New("Gemini returned an invalid token count")
	}
	return result.TotalTokens, nil
}

func readGeminiHTTPError(response *http.Response) error {
	errorBody, err := io.ReadAll(io.LimitReader(response.Body, maxGeminiErrorBytes+1))
	if err != nil {
		return fmt.Errorf("read Gemini error response: %w", err)
	}
	if len(errorBody) <= maxGeminiErrorBytes {
		var result geminiErrorResponse
		if err := json.Unmarshal(errorBody, &result); err == nil {
			message := strings.TrimSpace(result.Error.Message)
			if message != "" {
				return fmt.Errorf("Gemini returned HTTP %d: %s", response.StatusCode, message)
			}
		}
	}
	return fmt.Errorf("Gemini returned HTTP %d", response.StatusCode)
}

func generatedText(result geminiResponse) string {
	var reply strings.Builder
	if len(result.Candidates) > 0 {
		for _, part := range result.Candidates[0].Content.Parts {
			reply.WriteString(part.Text)
		}
	}
	return reply.String()
}

func isGoogleSheetsWriteTool(name string) bool {
	return name == "append_sheet_rows" || name == "update_sheet_cells"
}

func googleSheetsWriteApproved(prompt llm.Prompt, tool string, arguments json.RawMessage) bool {
	if prompt.MCPWriteConfirmedTool != tool || len(prompt.MCPWriteConfirmedArgs) == 0 {
		return false
	}
	requested, err := canonicalJSON(arguments)
	if err != nil {
		return false
	}
	confirmed, err := canonicalJSON(prompt.MCPWriteConfirmedArgs)
	return err == nil && bytes.Equal(requested, confirmed)
}

func googleSheetsConfirmationMessage(tool string, arguments json.RawMessage) (string, error) {
	if !isGoogleSheetsWriteTool(tool) || len(arguments) == 0 || !json.Valid(arguments) {
		return "", errors.New("Gemini requested an invalid Google Sheets write operation")
	}
	payload, err := json.Marshal(struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}{Tool: tool, Arguments: arguments})
	if err != nil {
		return "", fmt.Errorf("encode Google Sheets confirmation request: %w", err)
	}
	return "I have not changed the spreadsheet. Review this exact operation and reply exactly CONFIRM to apply it.\n" +
		"Pending Google Sheets change: " + string(payload) + "\n", nil
}

func canonicalJSON(value json.RawMessage) ([]byte, error) {
	if len(value) == 0 || !json.Valid(value) {
		return nil, errors.New("invalid JSON value")
	}
	decoder := json.NewDecoder(bytes.NewReader(value))
	decoder.UseNumber()
	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}
