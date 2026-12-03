package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxSheetsCells        = 10000
	maxSearchMatches      = 100
	maxSheetsBodyBytes    = 1 << 20
	maxSheetsErrorBytes   = 4 << 10
	maxSheetsRequestTime  = 15 * time.Second
	googleSheetsAPIOrigin = "https://sheets.googleapis.com/v4/spreadsheets/"
	searchSheetRange      = "A1:ZZ10000"
)

const sheetWriteInputSchema = `{
	"type": "object",
	"properties": {
		"spreadsheet_id": {"type": "string", "description": "ID of the user's selected spreadsheet"},
		"sheet_name": {"type": "string", "description": "Worksheet tab name"},
		"range": {"type": "string", "description": "A1 cell range within that worksheet"},
		"values": {
			"type": "array",
			"description": "Rows of string, numeric, boolean, or null cell values",
			"items": {
				"type": "array",
				"items": {
					"anyOf": [
						{"type": "string"},
						{"type": "number"},
						{"type": "boolean"},
						{"type": "null"}
					]
				}
			}
		}
	},
	"required": ["spreadsheet_id", "sheet_name", "range", "values"]
}`

var a1RangePattern = regexp.MustCompile(`^\$?[A-Za-z]{1,3}\$?\d*(?::\$?[A-Za-z]{1,3}\$?\d*)?$`)
var columnPattern = regexp.MustCompile(`^[A-Za-z]{1,3}$`)

type GoogleSheetsTools struct {
	accessToken   string
	spreadsheetID string
	client        *http.Client
	apiOrigin     string
}

type sheetDataInput struct {
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"ID of the user's selected spreadsheet"`
	SheetName     string `json:"sheet_name" jsonschema:"Worksheet tab name"`
	Range         string `json:"range" jsonschema:"A1 cell range within that worksheet, for example A1:C10"`
}

type sheetListInput struct {
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"ID of the user's selected spreadsheet"`
}

type sheetSearchInput struct {
	SpreadsheetID string `json:"spreadsheet_id" jsonschema:"ID of the user's selected spreadsheet"`
	SheetName     string `json:"sheet_name" jsonschema:"Worksheet tab name"`
	Column        string `json:"column" jsonschema:"Column letter or exact header name to search"`
	SearchValue   string `json:"search_value" jsonschema:"Text to find in the specified column"`
}

type sheetUpdateInput struct {
	SpreadsheetID string  `json:"spreadsheet_id" jsonschema:"ID of the user's selected spreadsheet"`
	SheetName     string  `json:"sheet_name" jsonschema:"Worksheet tab name"`
	Range         string  `json:"range" jsonschema:"A1 cell range within that worksheet to update"`
	Values        [][]any `json:"values" jsonschema:"Rows of cell values to write"`
}

type sheetAppendInput struct {
	SpreadsheetID string  `json:"spreadsheet_id" jsonschema:"ID of the user's selected spreadsheet"`
	SheetName     string  `json:"sheet_name" jsonschema:"Worksheet tab name"`
	Range         string  `json:"range" jsonschema:"A1 range in the worksheet used to locate the append table"`
	Values        [][]any `json:"values" jsonschema:"Rows of cell values to append"`
}

type sheetValuesOutput struct {
	Range          string  `json:"range"`
	MajorDimension string  `json:"majorDimension"`
	Values         [][]any `json:"values"`
}

type sheetListOutput struct {
	SpreadsheetID string     `json:"spreadsheet_id"`
	Worksheets    []sheetTab `json:"worksheets"`
}

type sheetTab struct {
	Title       string `json:"title"`
	SheetID     int64  `json:"sheet_id"`
	Index       int    `json:"index"`
	RowCount    int64  `json:"row_count"`
	ColumnCount int64  `json:"column_count"`
}

type sheetSearchMatch struct {
	Row    int   `json:"row"`
	Values []any `json:"values"`
}

type sheetSearchOutput struct {
	SpreadsheetID string             `json:"spreadsheet_id"`
	SheetName     string             `json:"sheet_name"`
	Matches       []sheetSearchMatch `json:"matches"`
	Truncated     bool               `json:"truncated"`
}

type sheetWriteOutput struct {
	SpreadsheetID  string `json:"spreadsheet_id"`
	UpdatedRange   string `json:"updated_range,omitempty"`
	UpdatedRows    int    `json:"updated_rows,omitempty"`
	UpdatedColumns int    `json:"updated_columns,omitempty"`
	UpdatedCells   int    `json:"updated_cells,omitempty"`
	TableRange     string `json:"table_range,omitempty"`
	AppendRange    string `json:"append_range,omitempty"`
}

type googleSheetUpdateResponse struct {
	SpreadsheetID  string `json:"spreadsheetId"`
	UpdatedRange   string `json:"updatedRange"`
	UpdatedRows    int    `json:"updatedRows"`
	UpdatedColumns int    `json:"updatedColumns"`
	UpdatedCells   int    `json:"updatedCells"`
}

func NewGoogleSheetsTools(accessToken, spreadsheetID string) *GoogleSheetsTools {
	return &GoogleSheetsTools{
		accessToken:   accessToken,
		spreadsheetID: spreadsheetID,
		client: &http.Client{
			Timeout: maxSheetsRequestTime,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		apiOrigin: googleSheetsAPIOrigin,
	}
}

func (tools *GoogleSheetsTools) Register(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "list_worksheets",
		Description: "List worksheet tabs and dimensions in the user's selected Google spreadsheet. Use this to discover real tab names before reading data.",
		Annotations: readOnlyAnnotations(),
	}, tools.listWorksheets)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_sheet_data",
		Description: "Read values from a range in the user's selected Google spreadsheet and worksheet. Results are limited to 10,000 cells.",
		Annotations: readOnlyAnnotations(),
	}, tools.getSheetData)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "search_sheet_rows",
		Description: "Search up to 10,000 returned cells for rows matching a value in a column or header. Results are limited to 100 rows.",
		Annotations: readOnlyAnnotations(),
	}, tools.searchSheetRows)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "append_sheet_rows",
		Description: "Append literal values to a table in the user's selected Google spreadsheet. This changes spreadsheet data; confirm the target and values with the user before calling.",
		InputSchema: json.RawMessage(sheetWriteInputSchema),
		Annotations: writeAnnotations(),
	}, tools.appendSheetRows)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "update_sheet_cells",
		Description: "Update literal values in a range in the user's selected Google spreadsheet. This changes spreadsheet data; confirm the target and values with the user before calling.",
		InputSchema: json.RawMessage(sheetWriteInputSchema),
		Annotations: writeAnnotations(),
	}, tools.updateSheetCells)
}

func (tools *GoogleSheetsTools) listWorksheets(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input sheetListInput,
) (*mcp.CallToolResult, sheetListOutput, error) {
	spreadsheetID, err := validateSelectedSpreadsheet(tools.spreadsheetID, input.SpreadsheetID)
	if err != nil {
		return nil, sheetListOutput{}, err
	}
	query := url.Values{}
	query.Set("fields", "sheets(properties(sheetId,title,index,gridProperties(rowCount,columnCount)))")
	endpoint := tools.apiOrigin + url.PathEscape(spreadsheetID) + "?" + query.Encode()
	responseBody, err := tools.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, sheetListOutput{}, err
	}
	var response struct {
		Sheets []struct {
			Properties struct {
				SheetID        int64  `json:"sheetId"`
				Title          string `json:"title"`
				Index          int    `json:"index"`
				GridProperties struct {
					RowCount    int64 `json:"rowCount"`
					ColumnCount int64 `json:"columnCount"`
				} `json:"gridProperties"`
			} `json:"properties"`
		} `json:"sheets"`
	}
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return nil, sheetListOutput{}, fmt.Errorf("decode Google Sheets worksheet list: %w", err)
	}
	output := sheetListOutput{
		SpreadsheetID: spreadsheetID,
		Worksheets:    make([]sheetTab, 0, len(response.Sheets)),
	}
	for _, sheet := range response.Sheets {
		output.Worksheets = append(output.Worksheets, sheetTab{
			Title:       sheet.Properties.Title,
			SheetID:     sheet.Properties.SheetID,
			Index:       sheet.Properties.Index,
			RowCount:    sheet.Properties.GridProperties.RowCount,
			ColumnCount: sheet.Properties.GridProperties.ColumnCount,
		})
	}
	return nil, output, nil
}

func (tools *GoogleSheetsTools) getSheetData(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input sheetDataInput,
) (*mcp.CallToolResult, sheetValuesOutput, error) {
	spreadsheetID, cellRange, err := validateSheetRequest(tools.spreadsheetID, input.SpreadsheetID, input.SheetName, input.Range)
	if err != nil {
		return nil, sheetValuesOutput{}, err
	}
	endpoint := tools.apiOrigin + url.PathEscape(spreadsheetID) + "/values/" +
		url.PathEscape(cellRange) + "?majorDimension=ROWS&valueRenderOption=FORMATTED_VALUE"
	responseBody, err := tools.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, sheetValuesOutput{}, err
	}
	var output sheetValuesOutput
	if err := json.Unmarshal(responseBody, &output); err != nil {
		return nil, sheetValuesOutput{}, fmt.Errorf("decode Google Sheets values: %w", err)
	}
	if countCells(output.Values) > maxSheetsCells {
		return nil, sheetValuesOutput{}, errors.New("Google Sheets result exceeded the 10,000-cell limit")
	}
	return nil, output, nil
}

func (tools *GoogleSheetsTools) searchSheetRows(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input sheetSearchInput,
) (*mcp.CallToolResult, sheetSearchOutput, error) {
	spreadsheetID, _, err := validateSheetRequest(
		tools.spreadsheetID, input.SpreadsheetID, input.SheetName, "A1",
	)
	if err != nil {
		return nil, sheetSearchOutput{}, err
	}
	column := strings.TrimSpace(input.Column)
	searchValue := strings.TrimSpace(input.SearchValue)
	if column == "" || len(column) > 128 || strings.ContainsAny(column, "\x00\r\n") {
		return nil, sheetSearchOutput{}, errors.New("a valid search column is required")
	}
	if searchValue == "" || len(searchValue) > 1024 {
		return nil, sheetSearchOutput{}, errors.New("a non-empty search value is required")
	}
	cellRange := makeSheetRange(input.SheetName, searchSheetRange)
	endpoint := tools.apiOrigin + url.PathEscape(spreadsheetID) + "/values/" +
		url.PathEscape(cellRange) + "?majorDimension=ROWS&valueRenderOption=FORMATTED_VALUE"
	responseBody, err := tools.request(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, sheetSearchOutput{}, err
	}
	var values sheetValuesOutput
	if err := json.Unmarshal(responseBody, &values); err != nil {
		return nil, sheetSearchOutput{}, fmt.Errorf("decode Google Sheets search data: %w", err)
	}
	if countCells(values.Values) > maxSheetsCells {
		return nil, sheetSearchOutput{}, errors.New("Google Sheets search exceeded the 10,000-cell limit")
	}
	columnIndex, err := searchColumnIndex(column, values.Values)
	if err != nil {
		return nil, sheetSearchOutput{}, err
	}
	result := sheetSearchOutput{
		SpreadsheetID: spreadsheetID,
		SheetName:     input.SheetName,
		Matches:       make([]sheetSearchMatch, 0),
	}
	needle := strings.ToLower(searchValue)
	for rowIndex, row := range values.Values {
		if rowIndex == 0 && !columnPattern.MatchString(column) {
			continue
		}
		if columnIndex >= len(row) {
			continue
		}
		if !strings.Contains(strings.ToLower(fmt.Sprint(row[columnIndex])), needle) {
			continue
		}
		if len(result.Matches) == maxSearchMatches {
			result.Truncated = true
			break
		}
		result.Matches = append(result.Matches, sheetSearchMatch{Row: rowIndex + 1, Values: row})
	}
	return nil, result, nil
}

func (tools *GoogleSheetsTools) updateSheetCells(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input sheetUpdateInput,
) (*mcp.CallToolResult, sheetWriteOutput, error) {
	spreadsheetID, cellRange, err := validateSheetRequest(
		tools.spreadsheetID, input.SpreadsheetID, input.SheetName, input.Range,
	)
	if err != nil {
		return nil, sheetWriteOutput{}, err
	}
	if err := validateSheetValues(input.Values); err != nil {
		return nil, sheetWriteOutput{}, err
	}
	endpoint := tools.apiOrigin + url.PathEscape(spreadsheetID) + "/values/" +
		url.PathEscape(cellRange) + "?valueInputOption=RAW"
	body, err := json.Marshal(map[string]any{
		"range":          cellRange,
		"majorDimension": "ROWS",
		"values":         input.Values,
	})
	if err != nil {
		return nil, sheetWriteOutput{}, fmt.Errorf("encode Google Sheets update: %w", err)
	}
	responseBody, err := tools.request(ctx, http.MethodPut, endpoint, body)
	if err != nil {
		return nil, sheetWriteOutput{}, err
	}
	var response googleSheetUpdateResponse
	if err := json.Unmarshal(responseBody, &response); err != nil {
		return nil, sheetWriteOutput{}, fmt.Errorf("decode Google Sheets update result: %w", err)
	}
	return nil, sheetWriteOutput{
		SpreadsheetID:  response.SpreadsheetID,
		UpdatedRange:   response.UpdatedRange,
		UpdatedRows:    response.UpdatedRows,
		UpdatedColumns: response.UpdatedColumns,
		UpdatedCells:   response.UpdatedCells,
	}, nil
}

func (tools *GoogleSheetsTools) appendSheetRows(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input sheetAppendInput,
) (*mcp.CallToolResult, sheetWriteOutput, error) {
	spreadsheetID, cellRange, err := validateSheetRequest(
		tools.spreadsheetID, input.SpreadsheetID, input.SheetName, input.Range,
	)
	if err != nil {
		return nil, sheetWriteOutput{}, err
	}
	if err := validateSheetValues(input.Values); err != nil {
		return nil, sheetWriteOutput{}, err
	}
	endpoint := tools.apiOrigin + url.PathEscape(spreadsheetID) + "/values/" +
		url.PathEscape(cellRange) + ":append?valueInputOption=RAW&insertDataOption=INSERT_ROWS"
	body, err := json.Marshal(map[string]any{
		"range":          cellRange,
		"majorDimension": "ROWS",
		"values":         input.Values,
	})
	if err != nil {
		return nil, sheetWriteOutput{}, fmt.Errorf("encode Google Sheets append: %w", err)
	}
	responseBody, err := tools.request(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return nil, sheetWriteOutput{}, err
	}
	var output struct {
		SpreadsheetID string `json:"spreadsheetId"`
		TableRange    string `json:"tableRange"`
		Updates       struct {
			UpdatedRange   string `json:"updatedRange"`
			UpdatedRows    int    `json:"updatedRows"`
			UpdatedColumns int    `json:"updatedColumns"`
			UpdatedCells   int    `json:"updatedCells"`
		} `json:"updates"`
	}
	if err := json.Unmarshal(responseBody, &output); err != nil {
		return nil, sheetWriteOutput{}, fmt.Errorf("decode Google Sheets append result: %w", err)
	}
	return nil, sheetWriteOutput{
		SpreadsheetID:  output.SpreadsheetID,
		TableRange:     output.TableRange,
		AppendRange:    output.Updates.UpdatedRange,
		UpdatedRows:    output.Updates.UpdatedRows,
		UpdatedColumns: output.Updates.UpdatedColumns,
		UpdatedCells:   output.Updates.UpdatedCells,
	}, nil
}

func (tools *GoogleSheetsTools) request(
	ctx context.Context,
	method string,
	endpoint string,
	body []byte,
) ([]byte, error) {
	if strings.TrimSpace(tools.accessToken) == "" {
		return nil, errors.New("Google Sheets is not connected for this user")
	}
	requestContext, cancel := context.WithTimeout(ctx, maxSheetsRequestTime)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create Google Sheets request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+tools.accessToken)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := tools.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Google Sheets request: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, maxSheetsBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read Google Sheets response: %w", err)
	}
	if len(responseBody) > maxSheetsBodyBytes {
		return nil, errors.New("Google Sheets response exceeded the size limit")
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		message := strings.TrimSpace(string(responseBody))
		if len(message) > maxSheetsErrorBytes {
			message = message[:maxSheetsErrorBytes]
		}
		return nil, fmt.Errorf("Google Sheets returned HTTP %d: %s", response.StatusCode, message)
	}
	return responseBody, nil
}

func validateSheetRequest(
	selectedSpreadsheetID string,
	requestedSpreadsheetID string,
	sheetName string,
	cellRange string,
) (string, string, error) {
	spreadsheetID, err := validateSelectedSpreadsheet(selectedSpreadsheetID, requestedSpreadsheetID)
	if err != nil {
		return "", "", err
	}
	sheetName = strings.TrimSpace(sheetName)
	cellRange = strings.TrimSpace(cellRange)
	if sheetName == "" || len(sheetName) > 128 || strings.ContainsAny(sheetName, "\x00\r\n") {
		return "", "", errors.New("a valid worksheet name is required")
	}
	if cellRange == "" || len(cellRange) > 512 || !a1RangePattern.MatchString(cellRange) {
		return "", "", errors.New("a valid A1 cell range is required")
	}
	return spreadsheetID, makeSheetRange(sheetName, cellRange), nil
}

func validateSelectedSpreadsheet(selectedSpreadsheetID, requestedSpreadsheetID string) (string, error) {
	selectedSpreadsheetID = strings.TrimSpace(selectedSpreadsheetID)
	requestedSpreadsheetID = strings.TrimSpace(requestedSpreadsheetID)
	if selectedSpreadsheetID == "" || len(selectedSpreadsheetID) > 256 ||
		strings.ContainsAny(selectedSpreadsheetID, "/?#\r\n") {
		return "", errors.New("a valid selected Google spreadsheet is required")
	}
	if requestedSpreadsheetID != selectedSpreadsheetID {
		return "", errors.New("spreadsheet_id must match the user's selected spreadsheet")
	}
	return selectedSpreadsheetID, nil
}

func makeSheetRange(sheetName, cellRange string) string {
	return "'" + strings.ReplaceAll(sheetName, "'", "''") + "'!" + cellRange
}

func searchColumnIndex(column string, rows [][]any) (int, error) {
	if columnPattern.MatchString(column) {
		index := 0
		for _, character := range strings.ToUpper(column) {
			index = index*26 + int(character-'A'+1)
		}
		return index - 1, nil
	}
	if len(rows) == 0 {
		return 0, errors.New("the worksheet has no header row to search")
	}
	for index, value := range rows[0] {
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(value)), strings.TrimSpace(column)) {
			return index, nil
		}
	}
	return 0, errors.New("the requested search column was not found in the header row")
}

func validateSheetValues(values [][]any) error {
	if len(values) == 0 || countCells(values) == 0 {
		return errors.New("at least one cell value is required")
	}
	if countCells(values) > maxSheetsCells {
		return errors.New("Google Sheets write exceeded the 10,000-cell limit")
	}
	for _, row := range values {
		for _, value := range row {
			switch value.(type) {
			case nil, string, bool, float64, float32, int, int32, int64, json.Number:
			default:
				return errors.New("Google Sheets values must be strings, numbers, booleans, or null")
			}
		}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("encode Google Sheets values: %w", err)
	}
	if len(encoded) > maxSheetsBodyBytes {
		return errors.New("Google Sheets write exceeded the 1 MiB request limit")
	}
	return nil
}

func countCells(values [][]any) int {
	count := 0
	for _, row := range values {
		count += len(row)
	}
	return count
}

func writeAnnotations() *mcp.ToolAnnotations {
	destructive := true
	openWorld := true
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    false,
		DestructiveHint: &destructive,
		OpenWorldHint:   &openWorld,
	}
}
