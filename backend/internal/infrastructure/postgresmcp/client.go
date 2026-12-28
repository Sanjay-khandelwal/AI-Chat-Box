package postgresmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ai-chat-box/internal/domain/llm"
)

const (
	maxMCPResponseBytes   = 1 << 20
	maxCachedToolSets     = 256
	mcpProtocolVersion    = "2025-03-26"
	resolverKeyHeader     = "X-MCP-Resolver-Key"
	resolverUserIDHeader  = "X-MCP-User-ID"
	protocolVersionHeader = "MCP-Protocol-Version"
)

type HTTPToolProvider struct {
	endpoint    string
	resolverKey string
	client      *http.Client
	toolsMu     sync.Mutex
	tools       map[string]cachedToolSet
}

type cachedToolSet struct {
	tools  []llm.Tool
	loaded time.Time
}

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpListToolsResult struct {
	Tools []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"inputSchema"`
	} `json:"tools"`
}

type mcpCallToolResult struct {
	Content           []json.RawMessage `json:"content"`
	StructuredContent json.RawMessage   `json:"structuredContent"`
	IsError           bool              `json:"isError"`
}

func NewHTTPToolProvider(endpoint, resolverKey string, timeout time.Duration) (*HTTPToolProvider, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return nil, err
	}
	if strings.TrimSpace(resolverKey) == "" {
		return nil, errors.New("MCP resolver key is required")
	}
	if len(resolverKey) < 32 {
		return nil, errors.New("MCP resolver key must contain at least 32 characters")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &HTTPToolProvider{
		endpoint:    endpoint,
		resolverKey: resolverKey,
		tools:       make(map[string]cachedToolSet),
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (provider *HTTPToolProvider) ListTools(ctx context.Context, userID string) ([]llm.Tool, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, errors.New("MCP user ID is required")
	}
	provider.toolsMu.Lock()
	defer provider.toolsMu.Unlock()
	now := time.Now()
	for cachedUserID, cached := range provider.tools {
		if now.Sub(cached.loaded) >= time.Minute {
			delete(provider.tools, cachedUserID)
		}
	}
	if cached, ok := provider.tools[userID]; ok && len(cached.tools) > 0 {
		return cloneTools(cached.tools), nil
	}
	if err := provider.initialize(ctx, userID); err != nil {
		return nil, err
	}
	result, err := provider.send(ctx, userID, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/list",
	})
	if err != nil {
		return nil, fmt.Errorf("list MCP tools: %w", err)
	}
	var response mcpListToolsResult
	if err := json.Unmarshal(result, &response); err != nil {
		return nil, fmt.Errorf("decode MCP tools: %w", err)
	}
	tools := make([]llm.Tool, 0, len(response.Tools))
	for _, tool := range response.Tools {
		if tool.Name == "" || len(tool.InputSchema) == 0 || !json.Valid(tool.InputSchema) {
			return nil, errors.New("MCP server returned a tool with an invalid schema")
		}
		tools = append(tools, llm.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: append(json.RawMessage(nil), tool.InputSchema...),
		})
	}
	if _, exists := provider.tools[userID]; !exists && len(provider.tools) >= maxCachedToolSets {
		oldestUserID := ""
		var oldestTime time.Time
		for cachedUserID, cached := range provider.tools {
			if oldestUserID == "" || cached.loaded.Before(oldestTime) {
				oldestUserID = cachedUserID
				oldestTime = cached.loaded
			}
		}
		delete(provider.tools, oldestUserID)
	}
	provider.tools[userID] = cachedToolSet{tools: cloneTools(tools), loaded: now}
	return tools, nil
}

func (provider *HTTPToolProvider) CallTool(
	ctx context.Context,
	userID string,
	name string,
	arguments json.RawMessage,
) (llm.ToolResult, error) {
	if strings.TrimSpace(userID) == "" {
		return llm.ToolResult{}, errors.New("MCP user ID is required")
	}
	if strings.TrimSpace(name) == "" {
		return llm.ToolResult{}, errors.New("MCP tool name is required")
	}
	if len(arguments) == 0 {
		arguments = json.RawMessage(`{}`)
	}
	if !json.Valid(arguments) {
		return llm.ToolResult{}, errors.New("MCP tool arguments are invalid JSON")
	}
	if err := provider.initialize(ctx, userID); err != nil {
		return llm.ToolResult{}, err
	}
	params, err := json.Marshal(struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}{Name: name, Arguments: arguments})
	if err != nil {
		return llm.ToolResult{}, fmt.Errorf("encode MCP tool call: %w", err)
	}
	result, err := provider.send(ctx, userID, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "tools/call",
		Params:  params,
	})
	if err != nil {
		return llm.ToolResult{}, fmt.Errorf("call MCP tool %q: %w", name, err)
	}
	var response mcpCallToolResult
	if err := json.Unmarshal(result, &response); err != nil {
		return llm.ToolResult{}, fmt.Errorf("decode MCP tool result: %w", err)
	}
	content, err := toolResponseJSON(response)
	if err != nil {
		return llm.ToolResult{}, err
	}
	return llm.ToolResult{Response: content, IsError: response.IsError}, nil
}

func (provider *HTTPToolProvider) initialize(ctx context.Context, userID string) error {
	params, err := json.Marshal(struct {
		ProtocolVersion string   `json:"protocolVersion"`
		Capabilities    struct{} `json:"capabilities"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
	}{
		ProtocolVersion: mcpProtocolVersion,
		ClientInfo: struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}{Name: "ai-chat-box", Version: "1.0.0"},
	})
	if err != nil {
		return fmt.Errorf("encode MCP initialize request: %w", err)
	}
	if _, err := provider.send(ctx, userID, jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
		Params:  params,
	}); err != nil {
		return fmt.Errorf("initialize MCP session: %w", err)
	}
	if err := provider.notifyInitialized(ctx, userID); err != nil {
		return fmt.Errorf("finish MCP initialization: %w", err)
	}
	return nil
}

func (provider *HTTPToolProvider) notifyInitialized(ctx context.Context, userID string) error {
	response, err := provider.post(ctx, userID, jsonRPCRequest{
		JSONRPC: "2.0",
		Method:  "notifications/initialized",
	})
	if err != nil {
		return fmt.Errorf("send MCP initialized notification: %w", err)
	}
	defer response.Body.Close()
	return nil
}

func (provider *HTTPToolProvider) send(
	ctx context.Context,
	userID string,
	rpcRequest jsonRPCRequest,
) (json.RawMessage, error) {
	response, err := provider.post(ctx, userID, rpcRequest)
	if err != nil {
		return nil, fmt.Errorf("send MCP request: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := readMCPResponseBody(response)
	if err != nil {
		return nil, err
	}
	var result jsonRPCResponse
	if err := json.Unmarshal(responseBody, &result); err != nil {
		return nil, fmt.Errorf("decode MCP JSON-RPC response: %w", err)
	}
	if result.Error != nil {
		return nil, fmt.Errorf("MCP JSON-RPC error %d: %s", result.Error.Code, result.Error.Message)
	}
	if len(result.Result) == 0 {
		return nil, errors.New("MCP returned an empty JSON-RPC result")
	}
	return result.Result, nil
}

func (provider *HTTPToolProvider) post(
	ctx context.Context,
	userID string,
	rpcRequest jsonRPCRequest,
) (*http.Response, error) {
	body, err := json.Marshal(rpcRequest)
	if err != nil {
		return nil, fmt.Errorf("encode MCP request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, provider.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create MCP request: %w", err)
	}
	provider.setHeaders(request, userID)
	response, err := provider.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send MCP HTTP request: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		response.Body.Close()
		return nil, fmt.Errorf("MCP returned HTTP %d", response.StatusCode)
	}
	return response, nil
}

func (provider *HTTPToolProvider) setHeaders(request *http.Request, userID string) {
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set(protocolVersionHeader, mcpProtocolVersion)
	request.Header.Set(resolverKeyHeader, provider.resolverKey)
	request.Header.Set(resolverUserIDHeader, userID)
}

func readMCPResponseBody(response *http.Response) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(response.Body, maxMCPResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read MCP response: %w", err)
	}
	if len(body) > maxMCPResponseBytes {
		return nil, errors.New("MCP response exceeded the size limit")
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil {
		return nil, fmt.Errorf("parse MCP response content type: %w", err)
	}
	if mediaType != "text/event-stream" {
		return body, nil
	}
	scanner := bufio.NewScanner(bytes.NewReader(body))
	scanner.Buffer(make([]byte, 4096), maxMCPResponseBytes)
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data != "" && data != "[DONE]" {
				return []byte(data), nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read MCP event stream: %w", err)
	}
	return nil, errors.New("MCP event stream contained no JSON-RPC response")
}

func toolResponseJSON(result mcpCallToolResult) (json.RawMessage, error) {
	if len(result.StructuredContent) > 0 && json.Valid(result.StructuredContent) {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(result.StructuredContent, &object); err == nil && object != nil {
			return append(json.RawMessage(nil), result.StructuredContent...), nil
		}
		return json.Marshal(map[string]json.RawMessage{"result": result.StructuredContent})
	}
	response := struct {
		Content []json.RawMessage `json:"content"`
	}{Content: result.Content}
	encoded, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("encode MCP tool result for Gemini: %w", err)
	}
	return encoded, nil
}

func validateEndpoint(value string) error {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return errors.New("MCP server URL must be an absolute HTTPS URL or a loopback HTTP URL")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" {
		if strings.EqualFold(parsed.Hostname(), "localhost") {
			return nil
		}
		if address := net.ParseIP(parsed.Hostname()); address != nil && address.IsLoopback() {
			return nil
		}
	}
	return errors.New("MCP server URL must use HTTPS except for loopback development")
}

func cloneTools(tools []llm.Tool) []llm.Tool {
	clone := make([]llm.Tool, len(tools))
	for index, tool := range tools {
		clone[index] = llm.Tool{
			Name:        tool.Name,
			Description: tool.Description,
			InputSchema: append(json.RawMessage(nil), tool.InputSchema...),
		}
	}
	return clone
}
