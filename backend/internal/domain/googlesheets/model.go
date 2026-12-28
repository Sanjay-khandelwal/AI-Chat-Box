package googlesheets

import (
	"context"
	"errors"
)

var (
	ErrUnavailable          = errors.New("Google Sheets is not configured")
	ErrUserNotFound         = errors.New("user not found")
	ErrNotConnected         = errors.New("Google Sheets service account is not connected")
	ErrInvalidCredentials   = errors.New("Google service-account key is invalid")
	ErrGoogleAPIUnavailable = errors.New("Google Sheets API is unavailable")
	ErrSpreadsheetNotFound  = errors.New("spreadsheet not found or not shared with the service account")
	ErrSpreadsheetNotPicked = errors.New("no Google spreadsheet is selected")
)

type Configuration struct {
	Configured          bool
	Connected           bool
	ServiceAccountEmail string
	SpreadsheetID       string
	SpreadsheetName     string
}

type Spreadsheet struct {
	ID   string
	Name string
}

type SpreadsheetPage struct {
	Spreadsheets  []Spreadsheet
	NextPageToken string
}

type MCPConfiguration struct {
	AccessToken   string
	SpreadsheetID string
}

type Repository interface {
	SaveCredentials(context.Context, string, []byte, string) error
	Get(context.Context, string) (Configuration, error)
	ResolveCredentials(context.Context, string) ([]byte, error)
	SaveSpreadsheet(context.Context, string, string, string) error
	Delete(context.Context, string) error
}
