package tools

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestValidateReadOnlyQuery(t *testing.T) {
	tests := []struct {
		name    string
		query   string
		wantErr bool
	}{
		{name: "select", query: "SELECT id FROM users"},
		{name: "select with trailing semicolon", query: " select 1; "},
		{name: "update", query: "UPDATE users SET email = 'x'", wantErr: true},
		{name: "delete", query: "DELETE FROM users", wantErr: true},
		{name: "data changing CTE", query: "WITH changed AS (DELETE FROM users RETURNING id) SELECT * FROM changed", wantErr: true},
		{name: "multiple statements", query: "SELECT 1; DELETE FROM users", wantErr: true},
		{name: "empty", query: "  ", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateReadOnlyQuery(test.query)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateReadOnlyQuery() error = %v, wantErr %t", err, test.wantErr)
			}
		})
	}
}

func TestRegisterTools(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	NewPostgresTools(nil).Register(server)
}

func TestReadOnlyQueryErrorIsUseful(t *testing.T) {
	_, err := validateReadOnlyQuery("DROP TABLE users")
	if err == nil || !strings.Contains(err.Error(), "SELECT") {
		t.Fatalf("expected a SELECT-only error, got %v", err)
	}
}
