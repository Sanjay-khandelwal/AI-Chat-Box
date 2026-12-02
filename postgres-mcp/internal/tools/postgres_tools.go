package tools

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultSchema    = "public"
	maxQueryRows     = 100
	maxQueryDuration = 10 * time.Second
)

type PostgresTools struct {
	database *sql.DB
}

type schemaInput struct {
	Schema string `json:"schema,omitempty" jsonschema:"schema to inspect; defaults to public"`
}

type describeTableInput struct {
	Schema string `json:"schema" jsonschema:"schema containing the table"`
	Table  string `json:"table" jsonschema:"table name to inspect"`
}

type queryInput struct {
	Query string `json:"query" jsonschema:"a single read-only SELECT statement"`
}

type tablesOutput struct {
	Tables []string `json:"tables"`
}

type tableColumn struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"`
}

type describeTableOutput struct {
	Schema  string        `json:"schema"`
	Table   string        `json:"table"`
	Columns []tableColumn `json:"columns"`
}

type queryOutput struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	RowCount  int      `json:"row_count"`
	Truncated bool     `json:"truncated"`
}

func NewPostgresTools(database *sql.DB) *PostgresTools {
	return &PostgresTools{database: database}
}

func (tools *PostgresTools) Register(server *mcp.Server) {
	mcp.AddTool(server, &mcp.Tool{
		Name:        "postgres_list_tables",
		Description: "List base tables in a PostgreSQL schema. Defaults to public.",
		Annotations: readOnlyAnnotations(),
	}, tools.listTables)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "postgres_describe_table",
		Description: "List columns, data types, nullability, and defaults for a table.",
		Annotations: readOnlyAnnotations(),
	}, tools.describeTable)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "postgres_query",
		Description: "Run one read-only SELECT query. Returns at most 100 rows; writes and multiple statements are rejected.",
		Annotations: readOnlyAnnotations(),
	}, tools.query)
}

func (tools *PostgresTools) listTables(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input schemaInput,
) (*mcp.CallToolResult, tablesOutput, error) {
	schema := strings.TrimSpace(input.Schema)
	if schema == "" {
		schema = defaultSchema
	}

	rows, err := tools.database.QueryContext(ctx, `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = $1 AND table_type = 'BASE TABLE'
		ORDER BY table_name`, schema)
	if err != nil {
		return nil, tablesOutput{}, fmt.Errorf("list PostgreSQL tables: %w", err)
	}
	defer rows.Close()

	result := tablesOutput{Tables: make([]string, 0)}
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			return nil, tablesOutput{}, fmt.Errorf("scan PostgreSQL table: %w", err)
		}
		result.Tables = append(result.Tables, table)
	}
	if err := rows.Err(); err != nil {
		return nil, tablesOutput{}, fmt.Errorf("iterate PostgreSQL tables: %w", err)
	}
	return nil, result, nil
}

func (tools *PostgresTools) describeTable(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input describeTableInput,
) (*mcp.CallToolResult, describeTableOutput, error) {
	schema := strings.TrimSpace(input.Schema)
	table := strings.TrimSpace(input.Table)
	if schema == "" || table == "" {
		return nil, describeTableOutput{}, errors.New("schema and table are required")
	}

	rows, err := tools.database.QueryContext(ctx, `
		SELECT column_name, data_type, is_nullable, column_default
		FROM information_schema.columns
		WHERE table_schema = $1 AND table_name = $2
		ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, describeTableOutput{}, fmt.Errorf("describe PostgreSQL table: %w", err)
	}
	defer rows.Close()

	result := describeTableOutput{
		Schema:  schema,
		Table:   table,
		Columns: make([]tableColumn, 0),
	}
	for rows.Next() {
		var column tableColumn
		var nullable string
		var defaultValue sql.NullString
		if err := rows.Scan(&column.Name, &column.DataType, &nullable, &defaultValue); err != nil {
			return nil, describeTableOutput{}, fmt.Errorf("scan PostgreSQL column: %w", err)
		}
		column.Nullable = nullable == "YES"
		if defaultValue.Valid {
			column.Default = defaultValue.String
		}
		result.Columns = append(result.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return nil, describeTableOutput{}, fmt.Errorf("iterate PostgreSQL columns: %w", err)
	}
	if len(result.Columns) == 0 {
		return nil, describeTableOutput{}, fmt.Errorf("table %q was not found in schema %q", table, schema)
	}
	return nil, result, nil
}

func (tools *PostgresTools) query(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input queryInput,
) (*mcp.CallToolResult, queryOutput, error) {
	query, err := validateReadOnlyQuery(input.Query)
	if err != nil {
		return nil, queryOutput{}, err
	}

	queryContext, cancel := context.WithTimeout(ctx, maxQueryDuration)
	defer cancel()

	transaction, err := tools.database.BeginTx(queryContext, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, queryOutput{}, fmt.Errorf("begin read-only PostgreSQL transaction: %w", err)
	}
	defer transaction.Rollback()

	rows, err := transaction.QueryContext(queryContext, query)
	if err != nil {
		return nil, queryOutput{}, fmt.Errorf("run PostgreSQL SELECT: %w", err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, queryOutput{}, fmt.Errorf("read PostgreSQL result columns: %w", err)
	}
	result := queryOutput{
		Columns: columns,
		Rows:    make([][]any, 0),
	}
	for rows.Next() {
		if len(result.Rows) == maxQueryRows {
			result.Truncated = true
			break
		}
		values := make([]any, len(columns))
		destinations := make([]any, len(columns))
		for index := range values {
			destinations[index] = &values[index]
		}
		if err := rows.Scan(destinations...); err != nil {
			return nil, queryOutput{}, fmt.Errorf("scan PostgreSQL query result: %w", err)
		}
		for index := range values {
			values[index] = normalizeValue(values[index])
		}
		result.Rows = append(result.Rows, values)
	}
	if err := rows.Err(); err != nil {
		return nil, queryOutput{}, fmt.Errorf("iterate PostgreSQL query results: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, queryOutput{}, fmt.Errorf("close PostgreSQL query results: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return nil, queryOutput{}, fmt.Errorf("finish read-only PostgreSQL transaction: %w", err)
	}
	result.RowCount = len(result.Rows)
	return nil, result, nil
}

func validateReadOnlyQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", errors.New("query cannot be empty")
	}
	if strings.Contains(query, ";") {
		query = strings.TrimSpace(strings.TrimSuffix(query, ";"))
		if strings.Contains(query, ";") {
			return "", errors.New("only one SQL statement is allowed")
		}
	}
	fields := strings.Fields(query)
	if len(fields) == 0 || !strings.EqualFold(fields[0], "SELECT") {
		return "", errors.New("only SELECT queries are allowed")
	}
	return query, nil
}

func normalizeValue(value any) any {
	switch typed := value.(type) {
	case []byte:
		return `\x` + hex.EncodeToString(typed)
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano)
	default:
		return value
	}
}

func readOnlyAnnotations() *mcp.ToolAnnotations {
	readOnly := false
	openWorld := false
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    true,
		DestructiveHint: &readOnly,
		OpenWorldHint:   &openWorld,
	}
}
