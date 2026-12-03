package postgresmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPToolProviderListsAndCallsToolsForUser(t *testing.T) {
	const userID = "authenticated-user"
	const resolverKey = "0123456789abcdef0123456789abcdef"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.Header.Get(resolverUserIDHeader); got != userID {
			t.Errorf("user ID header = %q, want %q", got, userID)
		}
		if got := request.Header.Get(resolverKeyHeader); got != resolverKey {
			t.Errorf("resolver key header = %q, want the configured key", got)
		}
		if got := request.Header.Get(protocolVersionHeader); got != mcpProtocolVersion {
			t.Errorf("protocol version = %q, want %q", got, mcpProtocolVersion)
		}
		if got := request.Header.Get("Authorization"); got != "" {
			t.Errorf("Authorization = %q, want no user's bearer token", got)
		}
		var rpc map[string]any
		if err := json.NewDecoder(request.Body).Decode(&rpc); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		switch rpc["method"] {
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
		case "initialize":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(writer, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		case "tools/list":
			writer.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(writer, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"tools\":[{\"name\":\"list_tables\",\"description\":\"List tables\",\"inputSchema\":{\"type\":\"object\",\"properties\":{\"schema\":{\"type\":\"string\"}}}}]}}\n\n")
		case "tools/call":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(writer, `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"tables":["customers"]},"content":[]}}`)
		default:
			t.Errorf("unexpected MCP method %v", rpc["method"])
			http.Error(writer, "unexpected method", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	provider, err := NewHTTPToolProvider(server.URL, resolverKey, time.Second)
	if err != nil {
		t.Fatalf("NewHTTPToolProvider() error = %v", err)
	}
	tools, err := provider.ListTools(context.Background(), userID)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "list_tables" {
		t.Fatalf("ListTools() = %+v", tools)
	}
	result, err := provider.CallTool(
		context.Background(),
		userID,
		"list_tables",
		json.RawMessage(`{"schema":"public"}`),
	)
	if err != nil {
		t.Fatalf("CallTool() error = %v", err)
	}
	if result.IsError || string(result.Response) != `{"tables":["customers"]}` {
		t.Fatalf("CallTool() = %+v", result)
	}
}

func TestHTTPToolProviderCachesToolsPerUser(t *testing.T) {
	listRequests := make(map[string]int)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		userID := request.Header.Get(resolverUserIDHeader)
		var rpc map[string]any
		if err := json.NewDecoder(request.Body).Decode(&rpc); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		switch rpc["method"] {
		case "notifications/initialized":
			writer.WriteHeader(http.StatusAccepted)
		case "initialize":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(writer, `{"jsonrpc":"2.0","id":1,"result":{}}`)
		case "tools/list":
			listRequests[userID]++
			name := strings.ReplaceAll(userID, "-", "_") + "_tool"
			writer.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(writer,
				"event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{\"tools\":[{\"name\":%q,\"description\":\"user tool\",\"inputSchema\":{\"type\":\"object\"}}]}}\n\n",
				name,
			)
		default:
			t.Errorf("unexpected MCP method %v", rpc["method"])
		}
	}))
	defer server.Close()

	provider, err := NewHTTPToolProvider(server.URL, strings.Repeat("k", 32), time.Second)
	if err != nil {
		t.Fatalf("NewHTTPToolProvider() error = %v", err)
	}
	firstUserTools, err := provider.ListTools(context.Background(), "user-a")
	if err != nil {
		t.Fatalf("ListTools(user-a) error = %v", err)
	}
	secondUserTools, err := provider.ListTools(context.Background(), "user-b")
	if err != nil {
		t.Fatalf("ListTools(user-b) error = %v", err)
	}
	cachedFirstUserTools, err := provider.ListTools(context.Background(), "user-a")
	if err != nil {
		t.Fatalf("second ListTools(user-a) error = %v", err)
	}
	if firstUserTools[0].Name != "user_a_tool" || secondUserTools[0].Name != "user_b_tool" {
		t.Fatalf("user tool lists = %q and %q", firstUserTools[0].Name, secondUserTools[0].Name)
	}
	if cachedFirstUserTools[0].Name != "user_a_tool" || listRequests["user-a"] != 1 || listRequests["user-b"] != 1 {
		t.Fatalf("cached list = %q, server list requests = %#v", cachedFirstUserTools[0].Name, listRequests)
	}
}

func TestNewHTTPToolProviderRejectsInsecureRemoteURL(t *testing.T) {
	_, err := NewHTTPToolProvider("http://mcp.example.com/mcp", strings.Repeat("k", 32), time.Second)
	if err == nil {
		t.Fatal("NewHTTPToolProvider() accepted non-loopback HTTP")
	}
}
