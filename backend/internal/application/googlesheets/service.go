package googlesheets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	domain "ai-chat-box/internal/domain/googlesheets"
	"ai-chat-box/internal/util"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	googleDriveFilesEndpoint = "https://www.googleapis.com/drive/v3/files"
	googleSheetsEndpoint     = "https://sheets.googleapis.com/v4/spreadsheets/"
	sheetsWriteScope         = "https://www.googleapis.com/auth/spreadsheets"
	driveMetadataScope       = "https://www.googleapis.com/auth/drive.metadata.readonly"
	maxServiceAccountKeySize = 64 << 10
	maxGoogleResponseBytes   = 1 << 20
	maxSpreadsheetPageSize   = 100
)

type Service interface {
	Enabled() bool
	Get(context.Context, string) (domain.Configuration, error)
	Connect(context.Context, string, []byte) (domain.Configuration, error)
	ListSpreadsheets(context.Context, string, string) (domain.SpreadsheetPage, error)
	SelectSpreadsheet(context.Context, string, string) (domain.Configuration, error)
	ResolveConnection(context.Context, string) (domain.MCPConfiguration, error)
	Delete(context.Context, string) error
}

type serviceAccountMetadata struct {
	Type        string `json:"type"`
	ClientEmail string `json:"client_email"`
}

type serviceAccount struct {
	email       string
	tokenSource oauth2.TokenSource
}

type driveSpreadsheet struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	MimeType string `json:"mimeType"`
}

type driveSpreadsheetPage struct {
	Files         []driveSpreadsheet `json:"files"`
	NextPageToken string             `json:"nextPageToken"`
}

type service struct {
	repository domain.Repository
	key        []byte
	httpClient *http.Client
	driveURL   string
	sheetsURL  string
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository, encryptionKey []byte) Service {
	return &service{
		repository: repository,
		key:        append([]byte(nil), encryptionKey...),
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		driveURL:  googleDriveFilesEndpoint,
		sheetsURL: googleSheetsEndpoint,
	}
}

func (service *service) Enabled() bool {
	return service != nil && service.repository != nil && len(service.key) == 32
}

func (service *service) Get(ctx context.Context, userID string) (domain.Configuration, error) {
	if !service.Enabled() {
		return domain.Configuration{}, domain.ErrUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	configuration, err := service.repository.Get(ctx, userID)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("load selected Google spreadsheet: %w", err)
	}
	return configuration, nil
}

func (service *service) Connect(
	ctx context.Context,
	userID string,
	credentialsJSON []byte,
) (domain.Configuration, error) {
	if !service.Enabled() {
		return domain.Configuration{}, domain.ErrUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return domain.Configuration{}, domain.ErrUserNotFound
	}
	if len(credentialsJSON) == 0 || len(credentialsJSON) > maxServiceAccountKeySize {
		return domain.Configuration{}, domain.ErrInvalidCredentials
	}
	account, err := newServiceAccount(credentialsJSON, service.httpClient)
	if err != nil {
		return domain.Configuration{}, domain.ErrInvalidCredentials
	}
	token, err := account.tokenSource.Token()
	if err != nil {
		return domain.Configuration{}, domain.ErrInvalidCredentials
	}
	endpoint, err := url.Parse(service.driveURL)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("parse Google Drive API URL: %w", err)
	}
	query := endpoint.Query()
	query.Set("q", "mimeType = 'application/vnd.google-apps.spreadsheet' and trashed = false")
	query.Set("pageSize", "1")
	query.Set("fields", "files(id,name,mimeType)")
	endpoint.RawQuery = query.Encode()
	_, status, err := service.googleRequest(ctx, http.MethodGet, endpoint.String(), token.AccessToken)
	if err != nil {
		return domain.Configuration{}, err
	}
	if status == http.StatusUnauthorized {
		return domain.Configuration{}, domain.ErrInvalidCredentials
	}
	if status == http.StatusForbidden {
		return domain.Configuration{}, domain.ErrGoogleAPIUnavailable
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return domain.Configuration{}, fmt.Errorf("Google Drive returned HTTP %d", status)
	}
	ciphertext, err := util.EncryptSecret(service.key, credentialsJSON)
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("encrypt Google service-account key: %w", err)
	}
	if err := service.repository.SaveCredentials(ctx, userID, ciphertext, account.email); err != nil {
		return domain.Configuration{}, fmt.Errorf("save Google service-account key: %w", err)
	}
	return service.Get(ctx, userID)
}

func (service *service) ListSpreadsheets(
	ctx context.Context,
	userID string,
	pageToken string,
) (domain.SpreadsheetPage, error) {
	account, err := service.accountForUser(ctx, userID)
	if err != nil {
		return domain.SpreadsheetPage{}, err
	}
	if len(pageToken) > 4096 {
		return domain.SpreadsheetPage{}, errors.New("invalid Google Drive page token")
	}
	token, err := account.tokenSource.Token()
	if err != nil {
		return domain.SpreadsheetPage{}, domain.ErrInvalidCredentials
	}
	endpoint, err := url.Parse(service.driveURL)
	if err != nil {
		return domain.SpreadsheetPage{}, fmt.Errorf("parse Google Drive API URL: %w", err)
	}
	query := endpoint.Query()
	query.Set("q", "mimeType = 'application/vnd.google-apps.spreadsheet' and trashed = false")
	query.Set("pageSize", fmt.Sprint(maxSpreadsheetPageSize))
	query.Set("orderBy", "name")
	query.Set("fields", "nextPageToken,files(id,name,mimeType)")
	query.Set("supportsAllDrives", "true")
	query.Set("includeItemsFromAllDrives", "true")
	if pageToken != "" {
		query.Set("pageToken", pageToken)
	}
	endpoint.RawQuery = query.Encode()
	body, status, err := service.googleRequest(ctx, http.MethodGet, endpoint.String(), token.AccessToken)
	if err != nil {
		return domain.SpreadsheetPage{}, err
	}
	if status == http.StatusUnauthorized {
		return domain.SpreadsheetPage{}, domain.ErrInvalidCredentials
	}
	if status == http.StatusForbidden {
		return domain.SpreadsheetPage{}, domain.ErrGoogleAPIUnavailable
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return domain.SpreadsheetPage{}, fmt.Errorf("Google Drive returned HTTP %d", status)
	}
	var response driveSpreadsheetPage
	if err := json.Unmarshal(body, &response); err != nil {
		return domain.SpreadsheetPage{}, fmt.Errorf("decode Google Drive spreadsheet list: %w", err)
	}
	page := domain.SpreadsheetPage{NextPageToken: response.NextPageToken}
	for _, file := range response.Files {
		if file.ID != "" && file.Name != "" && file.MimeType == "application/vnd.google-apps.spreadsheet" {
			page.Spreadsheets = append(page.Spreadsheets, domain.Spreadsheet{ID: file.ID, Name: file.Name})
		}
	}
	return page, nil
}

func (service *service) SelectSpreadsheet(
	ctx context.Context,
	userID string,
	spreadsheetID string,
) (domain.Configuration, error) {
	account, err := service.accountForUser(ctx, userID)
	if err != nil {
		return domain.Configuration{}, err
	}
	if !validSpreadsheetID(spreadsheetID) {
		return domain.Configuration{}, domain.ErrSpreadsheetNotFound
	}
	token, err := account.tokenSource.Token()
	if err != nil {
		return domain.Configuration{}, domain.ErrInvalidCredentials
	}
	endpoint := strings.TrimRight(service.driveURL, "/") + "/" + url.PathEscape(spreadsheetID)
	query := url.Values{
		"fields":            {"id,name,mimeType"},
		"supportsAllDrives": {"true"},
	}
	body, status, err := service.googleRequest(
		ctx, http.MethodGet, endpoint+"?"+query.Encode(), token.AccessToken,
	)
	if err != nil {
		return domain.Configuration{}, err
	}
	if status == http.StatusNotFound {
		return domain.Configuration{}, domain.ErrSpreadsheetNotFound
	}
	if status == http.StatusForbidden {
		return domain.Configuration{}, domain.ErrGoogleAPIUnavailable
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return domain.Configuration{}, fmt.Errorf("Google Drive returned HTTP %d", status)
	}
	var file driveSpreadsheet
	if err := json.Unmarshal(body, &file); err != nil {
		return domain.Configuration{}, fmt.Errorf("decode Google Drive spreadsheet: %w", err)
	}
	if file.ID != spreadsheetID || file.Name == "" ||
		file.MimeType != "application/vnd.google-apps.spreadsheet" {
		return domain.Configuration{}, domain.ErrSpreadsheetNotFound
	}
	sheetURL := strings.TrimRight(service.sheetsURL, "/") + "/" + url.PathEscape(spreadsheetID)
	sheetURL += "?fields=spreadsheetId,properties(title)"
	sheetBody, status, err := service.googleRequest(ctx, http.MethodGet, sheetURL, token.AccessToken)
	if err != nil {
		return domain.Configuration{}, err
	}
	if status == http.StatusNotFound {
		return domain.Configuration{}, domain.ErrSpreadsheetNotFound
	}
	if status == http.StatusForbidden {
		return domain.Configuration{}, domain.ErrGoogleAPIUnavailable
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return domain.Configuration{}, domain.ErrGoogleAPIUnavailable
	}
	var sheetMetadata struct {
		SpreadsheetID string `json:"spreadsheetId"`
	}
	if err := json.Unmarshal(sheetBody, &sheetMetadata); err != nil {
		return domain.Configuration{}, fmt.Errorf("decode Google Sheets metadata: %w", err)
	}
	if sheetMetadata.SpreadsheetID != spreadsheetID {
		return domain.Configuration{}, domain.ErrSpreadsheetNotFound
	}
	if err := service.repository.SaveSpreadsheet(ctx, userID, file.ID, file.Name); err != nil {
		return domain.Configuration{}, fmt.Errorf("save selected Google spreadsheet: %w", err)
	}
	return service.Get(ctx, userID)
}

func (service *service) ResolveConnection(
	ctx context.Context,
	userID string,
) (domain.MCPConfiguration, error) {
	configuration, err := service.Get(ctx, userID)
	if err != nil {
		return domain.MCPConfiguration{}, err
	}
	if !configuration.Configured {
		return domain.MCPConfiguration{}, domain.ErrNotConnected
	}
	if !configuration.Connected || configuration.SpreadsheetID == "" {
		return domain.MCPConfiguration{}, domain.ErrSpreadsheetNotPicked
	}
	account, err := service.accountForUser(ctx, userID)
	if err != nil {
		return domain.MCPConfiguration{}, err
	}
	token, err := account.tokenSource.Token()
	if err != nil {
		return domain.MCPConfiguration{}, domain.ErrInvalidCredentials
	}
	return domain.MCPConfiguration{
		AccessToken:   token.AccessToken,
		SpreadsheetID: configuration.SpreadsheetID,
	}, nil
}

func (service *service) Delete(ctx context.Context, userID string) error {
	if !service.Enabled() {
		return domain.ErrUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return domain.ErrUserNotFound
	}
	if err := service.repository.Delete(ctx, userID); err != nil {
		return fmt.Errorf("disconnect Google Sheets: %w", err)
	}
	return nil
}

func (service *service) accountForUser(
	ctx context.Context,
	userID string,
) (*serviceAccount, error) {
	if !service.Enabled() {
		return nil, domain.ErrUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return nil, domain.ErrUserNotFound
	}
	ciphertext, err := service.repository.ResolveCredentials(ctx, userID)
	if err != nil {
		return nil, err
	}
	credentialsJSON, err := util.DecryptSecret(service.key, ciphertext)
	if err != nil {
		return nil, fmt.Errorf("decrypt Google service-account key: %w", err)
	}
	account, err := newServiceAccount(credentialsJSON, service.httpClient)
	if err != nil {
		return nil, domain.ErrInvalidCredentials
	}
	return account, nil
}

func newServiceAccount(credentialsJSON []byte, httpClient *http.Client) (*serviceAccount, error) {
	var metadata serviceAccountMetadata
	if err := json.Unmarshal(credentialsJSON, &metadata); err != nil {
		return nil, err
	}
	if metadata.Type != "service_account" || strings.TrimSpace(metadata.ClientEmail) == "" {
		return nil, errors.New("Google key is not a service-account JSON key")
	}
	jwtConfig, err := google.JWTConfigFromJSON(
		credentialsJSON, sheetsWriteScope, driveMetadataScope,
	)
	if err != nil {
		return nil, err
	}
	tokenContext := context.WithValue(context.Background(), oauth2.HTTPClient, httpClient)
	return &serviceAccount{
		email:       metadata.ClientEmail,
		tokenSource: jwtConfig.TokenSource(tokenContext),
	}, nil
}

func (service *service) googleRequest(
	ctx context.Context,
	method string,
	endpoint string,
	accessToken string,
) ([]byte, int, error) {
	requestContext, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestContext, method, endpoint, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create Google API request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+accessToken)
	response, err := service.httpClient.Do(request)
	if err != nil {
		return nil, 0, fmt.Errorf("send Google API request: %w", err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, maxGoogleResponseBytes+1))
	if err != nil {
		return nil, 0, fmt.Errorf("read Google API response: %w", err)
	}
	if len(body) > maxGoogleResponseBytes {
		return nil, 0, errors.New("Google API response exceeded the size limit")
	}
	return body, response.StatusCode, nil
}

func validSpreadsheetID(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 256 && !strings.ContainsAny(value, "/?#\r\n")
}
