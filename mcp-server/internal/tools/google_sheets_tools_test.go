package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGoogleSheetsWriteToolsExposeGeminiCompatibleCellValueSchema(t *testing.T) {
	ctx := context.Background()
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1.0.0"}, nil)
	NewGoogleSheetsTools("token", "sheet").Register(server)

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP server: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	defer clientSession.Close()

	result, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	writeTools := map[string]bool{
		"append_sheet_rows":  false,
		"update_sheet_cells": false,
	}
	for _, tool := range result.Tools {
		if _, isWriteTool := writeTools[tool.Name]; !isWriteTool {
			continue
		}
		encodedSchema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("encode %s input schema: %v", tool.Name, err)
		}
		var schema struct {
			Properties map[string]struct {
				Items struct {
					Items struct {
						AnyOf []struct {
							Type string `json:"type"`
						} `json:"anyOf"`
					} `json:"items"`
				} `json:"items"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(encodedSchema, &schema); err != nil {
			t.Fatalf("decode %s input schema: %v", tool.Name, err)
		}
		values := schema.Properties["values"].Items.Items.AnyOf
		gotTypes := make(map[string]bool, len(values))
		for _, value := range values {
			gotTypes[value.Type] = true
		}
		for _, expected := range []string{"string", "number", "boolean", "null"} {
			if !gotTypes[expected] {
				t.Errorf("%s values schema omits %q cell values: %s", tool.Name, expected, encodedSchema)
			}
		}
		writeTools[tool.Name] = true
	}
	for name, found := range writeTools {
		if !found {
			t.Errorf("MCP tools/list omitted %s", name)
		}
	}
}

func TestGoogleSheetsToolsListSelectedSpreadsheetWorksheets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/v4/spreadsheets/selected-sheet" {
			t.Errorf("request = %s %s, want selected spreadsheet metadata GET", request.Method, request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer user-access-token" {
			t.Errorf("Authorization = %q, want user access token", got)
		}
		if got := request.URL.Query().Get("fields"); !strings.Contains(got, "title") ||
			!strings.Contains(got, "gridProperties") {
			t.Errorf("fields query = %q, want worksheet titles and dimensions", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"sheets":[
			{"properties":{"sheetId":0,"title":"Dec - 2026","index":0,"gridProperties":{"rowCount":1000,"columnCount":9}}},
			{"properties":{"sheetId":4,"title":"Projects","index":1,"gridProperties":{"rowCount":200,"columnCount":5}}}
		]}`))
	}))
	defer server.Close()

	tools := NewGoogleSheetsTools("user-access-token", "selected-sheet")
	tools.apiOrigin = server.URL + "/v4/spreadsheets/"
	_, output, err := tools.listWorksheets(context.Background(), nil, sheetListInput{
		SpreadsheetID: "selected-sheet",
	})
	if err != nil {
		t.Fatalf("listWorksheets() error = %v", err)
	}
	if output.SpreadsheetID != "selected-sheet" || len(output.Worksheets) != 2 {
		t.Fatalf("worksheet list = %+v", output)
	}
	if output.Worksheets[0].Title != "Dec - 2026" ||
		output.Worksheets[0].RowCount != 1000 ||
		output.Worksheets[0].ColumnCount != 9 {
		t.Fatalf("first worksheet = %+v", output.Worksheets[0])
	}
}

func TestGoogleSheetsToolsCannotListOtherSpreadsheetWorksheets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unexpected Google request for a foreign spreadsheet")
	}))
	defer server.Close()

	tools := NewGoogleSheetsTools("user-access-token", "selected-sheet")
	tools.apiOrigin = server.URL + "/v4/spreadsheets/"
	_, _, err := tools.listWorksheets(context.Background(), nil, sheetListInput{
		SpreadsheetID: "other-sheet",
	})
	if err == nil || !strings.Contains(err.Error(), "selected spreadsheet") {
		t.Fatalf("listWorksheets() error = %v, want selected-spreadsheet restriction", err)
	}
}

func TestValidateSheetRequestRestrictsSpreadsheetAndRange(t *testing.T) {
	tests := []struct {
		name                 string
		selectedSpreadsheet  string
		requestedSpreadsheet string
		sheetName            string
		cellRange            string
		wantErr              bool
	}{
		{
			name: "valid range", selectedSpreadsheet: "selected-id",
			requestedSpreadsheet: "selected-id", sheetName: "Sheet 1", cellRange: "A1:C4",
		},
		{
			name: "different spreadsheet", selectedSpreadsheet: "selected-id",
			requestedSpreadsheet: "other-id", sheetName: "Sheet1", cellRange: "A1",
			wantErr: true,
		},
		{
			name: "invalid range", selectedSpreadsheet: "selected-id",
			requestedSpreadsheet: "selected-id", sheetName: "Sheet1", cellRange: "Sheet2!A1",
			wantErr: true,
		},
		{
			name: "invalid spreadsheet path", selectedSpreadsheet: "../other",
			requestedSpreadsheet: "../other", sheetName: "Sheet1", cellRange: "A1",
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := validateSheetRequest(
				test.selectedSpreadsheet,
				test.requestedSpreadsheet,
				test.sheetName,
				test.cellRange,
			)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateSheetRequest() error = %v, wantErr %t", err, test.wantErr)
			}
		})
	}
}

func TestValidateSheetValuesCapsCellsAndRejectsObjects(t *testing.T) {
	tooManyCells := make([][]any, 101)
	for index := range tooManyCells {
		tooManyCells[index] = make([]any, 100)
	}
	if err := validateSheetValues(tooManyCells); err == nil {
		t.Fatal("validateSheetValues() accepted more than 10,000 cells")
	}
	if err := validateSheetValues([][]any{{"name", "total"}, {"item", 2}}); err != nil {
		t.Fatalf("validateSheetValues() rejected a valid table: %v", err)
	}
	if err := validateSheetValues([][]any{{map[string]any{"formula": "=A1"}}}); err == nil {
		t.Fatal("validateSheetValues() accepted an object as a cell value")
	}
}

func TestGoogleSheetsToolsReadSearchAppendAndUpdate(t *testing.T) {
	var appended, updated bool
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if got := request.Header.Get("Authorization"); got != "Bearer user-access-token" {
			t.Errorf("Authorization = %q, want user access token", got)
		}
		writer.Header().Set("Content-Type", "application/json")
		switch request.Method {
		case http.MethodGet:
			if strings.Contains(request.URL.Path, "A1:ZZ10000") ||
				strings.Contains(request.URL.EscapedPath(), "A1%3AZZ10000") {
				_, _ = writer.Write([]byte(`{"range":"'Sheet 1'!A1:ZZ10000","majorDimension":"ROWS","values":[["name","status"],["Ada","Approved"],["Linus","Pending"]]}`))
				return
			}
			_, _ = writer.Write([]byte(`{"range":"'Sheet 1'!A1:B1","majorDimension":"ROWS","values":[["name","amount"]]}`))
		case http.MethodPut:
			if got := request.URL.Query().Get("valueInputOption"); got != "RAW" {
				t.Errorf("valueInputOption = %q, want RAW", got)
			}
			var body struct {
				Values [][]any `json:"values"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode update request: %v", err)
			}
			if len(body.Values) != 1 || len(body.Values[0]) != 2 || body.Values[0][0] != "item" {
				t.Errorf("update values = %#v", body.Values)
			}
			updated = true
			_, _ = writer.Write([]byte(`{"spreadsheetId":"selected-sheet","updatedRange":"'Sheet 1'!A1:B1","updatedRows":1,"updatedColumns":2,"updatedCells":2}`))
		case http.MethodPost:
			if !strings.HasSuffix(request.URL.Path, ":append") {
				t.Errorf("append path = %q, want :append", request.URL.Path)
			}
			var body struct {
				Values [][]any `json:"values"`
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Errorf("decode append request: %v", err)
			}
			if len(body.Values) != 1 || body.Values[0][0] != "new item" {
				t.Errorf("append values = %#v", body.Values)
			}
			appended = true
			_, _ = writer.Write([]byte(`{"spreadsheetId":"selected-sheet","tableRange":"'Sheet 1'!A1:B3","updates":{"updatedRange":"'Sheet 1'!A4:B4","updatedRows":1,"updatedColumns":2,"updatedCells":2}}`))
		default:
			t.Errorf("unexpected method %s", request.Method)
			http.Error(writer, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()

	tools := NewGoogleSheetsTools("user-access-token", "selected-sheet")
	tools.apiOrigin = server.URL + "/v4/spreadsheets/"
	_, readOutput, err := tools.getSheetData(context.Background(), nil, sheetDataInput{
		SpreadsheetID: "selected-sheet", SheetName: "Sheet 1", Range: "A1:B1",
	})
	if err != nil {
		t.Fatalf("getSheetData() error = %v", err)
	}
	if len(readOutput.Values) != 1 || readOutput.Values[0][0] != "name" {
		t.Fatalf("read values = %#v", readOutput.Values)
	}

	_, searchOutput, err := tools.searchSheetRows(context.Background(), nil, sheetSearchInput{
		SpreadsheetID: "selected-sheet", SheetName: "Sheet 1", Column: "status", SearchValue: "approved",
	})
	if err != nil {
		t.Fatalf("searchSheetRows() error = %v", err)
	}
	if len(searchOutput.Matches) != 1 || searchOutput.Matches[0].Row != 2 ||
		searchOutput.Matches[0].Values[0] != "Ada" {
		t.Fatalf("search matches = %#v", searchOutput.Matches)
	}

	_, writeOutput, err := tools.updateSheetCells(context.Background(), nil, sheetUpdateInput{
		SpreadsheetID: "selected-sheet", SheetName: "Sheet 1", Range: "A1:B1",
		Values: [][]any{{"item", 12}},
	})
	if err != nil {
		t.Fatalf("updateSheetCells() error = %v", err)
	}
	if writeOutput.UpdatedCells != 2 || !strings.Contains(writeOutput.UpdatedRange, "A1:B1") {
		t.Fatalf("update result = %+v", writeOutput)
	}
	_, appendOutput, err := tools.appendSheetRows(context.Background(), nil, sheetAppendInput{
		SpreadsheetID: "selected-sheet", SheetName: "Sheet 1", Range: "A1:B3",
		Values: [][]any{{"new item", 24}},
	})
	if err != nil {
		t.Fatalf("appendSheetRows() error = %v", err)
	}
	if appendOutput.UpdatedCells != 2 || !appended || !updated {
		t.Fatalf("append result = %+v; appended=%t updated=%t", appendOutput, appended, updated)
	}
}

func TestGoogleSheetsToolsRejectForeignSpreadsheetBeforeRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unexpected Google request for a foreign spreadsheet")
	}))
	defer server.Close()
	tools := NewGoogleSheetsTools("user-access-token", "selected-sheet")
	tools.apiOrigin = server.URL + "/v4/spreadsheets/"
	_, _, err := tools.getSheetData(context.Background(), nil, sheetDataInput{
		SpreadsheetID: "other-sheet", SheetName: "Sheet1", Range: "A1",
	})
	if err == nil || !strings.Contains(err.Error(), "selected spreadsheet") {
		t.Fatalf("getSheetData() error = %v, want selected-spreadsheet restriction", err)
	}
}

func TestGoogleSheetsToolsRejectMissingAccessToken(t *testing.T) {
	tools := NewGoogleSheetsTools("", "sheet-id")
	_, _, err := tools.getSheetData(context.Background(), nil, sheetDataInput{
		SpreadsheetID: "sheet-id", SheetName: "Sheet1", Range: "A1",
	})
	if err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Fatalf("getSheetData() error = %v, want not connected", err)
	}
}
