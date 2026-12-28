package googlesheets

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "ai-chat-box/internal/domain/googlesheets"
	"ai-chat-box/internal/util"
)

type fakeGoogleSheetsRepository struct {
	rows map[string]fakeGoogleSheetsRow
}

type fakeGoogleSheetsRow struct {
	ciphertext      []byte
	email           string
	spreadsheetID   string
	spreadsheetName string
}

func (repository *fakeGoogleSheetsRepository) SaveCredentials(
	_ context.Context,
	userID string,
	ciphertext []byte,
	email string,
) error {
	if repository.rows == nil {
		repository.rows = make(map[string]fakeGoogleSheetsRow)
	}
	repository.rows[userID] = fakeGoogleSheetsRow{
		ciphertext: append([]byte(nil), ciphertext...),
		email:      email,
	}
	return nil
}

func (repository *fakeGoogleSheetsRepository) Get(
	_ context.Context,
	userID string,
) (domain.Configuration, error) {
	row, ok := repository.rows[userID]
	if !ok {
		return domain.Configuration{}, nil
	}
	return domain.Configuration{
		Configured:          true,
		Connected:           row.spreadsheetID != "",
		ServiceAccountEmail: row.email,
		SpreadsheetID:       row.spreadsheetID,
		SpreadsheetName:     row.spreadsheetName,
	}, nil
}

func (repository *fakeGoogleSheetsRepository) ResolveCredentials(
	_ context.Context,
	userID string,
) ([]byte, error) {
	row, ok := repository.rows[userID]
	if !ok {
		return nil, domain.ErrNotConnected
	}
	return append([]byte(nil), row.ciphertext...), nil
}

func (repository *fakeGoogleSheetsRepository) SaveSpreadsheet(
	_ context.Context,
	userID string,
	id string,
	name string,
) error {
	row, ok := repository.rows[userID]
	if !ok {
		return domain.ErrNotConnected
	}
	row.spreadsheetID = id
	row.spreadsheetName = name
	repository.rows[userID] = row
	return nil
}

func (repository *fakeGoogleSheetsRepository) Delete(_ context.Context, userID string) error {
	delete(repository.rows, userID)
	return nil
}

func TestServiceAccountBrowseSelectAndResolve(t *testing.T) {
	var tokenRequests int
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/token" {
			if err := request.ParseForm(); err != nil {
				t.Errorf("parse token request: %v", err)
			}
			if request.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
				t.Errorf("grant type = %q, want JWT bearer", request.Form.Get("grant_type"))
			}
			assertion := strings.Split(request.Form.Get("assertion"), ".")
			if len(assertion) != 3 {
				t.Errorf("assertion has %d parts, want 3", len(assertion))
			} else {
				claimsJSON, err := base64.RawURLEncoding.DecodeString(assertion[1])
				if err != nil {
					t.Errorf("decode assertion claims: %v", err)
				} else {
					var claims struct {
						Scope string `json:"scope"`
						Iss   string `json:"iss"`
						Aud   string `json:"aud"`
					}
					if err := json.Unmarshal(claimsJSON, &claims); err != nil {
						t.Errorf("parse assertion claims: %v", err)
					} else if !strings.Contains(claims.Scope, sheetsWriteScope) ||
						!strings.Contains(claims.Scope, driveMetadataScope) ||
						claims.Iss != "sheets@example.iam.gserviceaccount.com" ||
						claims.Aud != server.URL+"/token" {
						t.Errorf("JWT claims = %#v, want Sheets/Drive scopes and service-account email", claims)
					}
				}
			}
			tokenRequests++
			var token string
			if len(assertion) == 3 {
				claimsJSON, err := base64.RawURLEncoding.DecodeString(assertion[1])
				if err == nil {
					var claims struct {
						Issuer string `json:"iss"`
					}
					if json.Unmarshal(claimsJSON, &claims) == nil {
						token = strings.TrimSuffix(strings.Split(claims.Issuer, "@")[0], ".") + "-access-token"
					}
				}
			}
			writer.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(writer, `{"access_token":%q,"token_type":"Bearer","expires_in":3600}`, token)
			return
		}
		if !strings.HasPrefix(request.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("Authorization = %q, want a service-account token", request.Header.Get("Authorization"))
		}
		writer.Header().Set("Content-Type", "application/json")
		if request.Method == http.MethodGet && request.URL.Path == "/drive/v3/files" {
			if !strings.Contains(request.URL.Query().Get("q"), "application/vnd.google-apps.spreadsheet") {
				t.Errorf("Drive query did not filter spreadsheets: %q", request.URL.Query().Get("q"))
			}
			_, _ = writer.Write([]byte(`{"files":[{"id":"sheet-123","name":"Shared budget","mimeType":"application/vnd.google-apps.spreadsheet"}],"nextPageToken":"next"}`))
			return
		}
		if request.Method == http.MethodGet && request.URL.Path == "/drive/v3/files/sheet-123" {
			_, _ = writer.Write([]byte(`{"id":"sheet-123","name":"Shared budget","mimeType":"application/vnd.google-apps.spreadsheet"}`))
			return
		}
		if request.Method == http.MethodGet && request.URL.Path == "/v4/spreadsheets/sheet-123" {
			_, _ = writer.Write([]byte(`{"spreadsheetId":"sheet-123","properties":{"title":"Shared budget"}}`))
			return
		}
		http.NotFound(writer, request)
	}))
	defer server.Close()

	repository := &fakeGoogleSheetsRepository{}
	encryptionKey := []byte(strings.Repeat("x", 32))
	sheetsService := NewService(repository, encryptionKey).(*service)
	sheetsService.driveURL = server.URL + "/drive/v3/files"
	sheetsService.sheetsURL = server.URL + "/v4/spreadsheets/"
	credentialsJSON := makeServiceAccountJSON(t, server.URL+"/token", "sheets@example.iam.gserviceaccount.com")

	configuration, err := sheetsService.Connect(context.Background(), "user-id", credentialsJSON)
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	if !configuration.Configured || configuration.Connected ||
		configuration.ServiceAccountEmail != "sheets@example.iam.gserviceaccount.com" {
		t.Fatalf("Connect() configuration = %#v", configuration)
	}
	stored, err := repository.ResolveCredentials(context.Background(), "user-id")
	if err != nil {
		t.Fatalf("ResolveCredentials() error = %v", err)
	}
	if strings.Contains(string(stored), string(credentialsJSON)) {
		t.Fatal("repository stored the service-account JSON without encryption")
	}
	decrypted, err := util.DecryptSecret(encryptionKey, stored)
	if err != nil || string(decrypted) != string(credentialsJSON) {
		t.Fatalf("encrypted credential roundtrip: err=%v", err)
	}

	page, err := sheetsService.ListSpreadsheets(context.Background(), "user-id", "")
	if err != nil {
		t.Fatalf("ListSpreadsheets() error = %v", err)
	}
	if len(page.Spreadsheets) != 1 || page.Spreadsheets[0].ID != "sheet-123" ||
		page.Spreadsheets[0].Name != "Shared budget" || page.NextPageToken != "next" {
		t.Fatalf("spreadsheet page = %#v", page)
	}

	configuration, err = sheetsService.SelectSpreadsheet(context.Background(), "user-id", "sheet-123")
	if err != nil {
		t.Fatalf("SelectSpreadsheet() error = %v", err)
	}
	if !configuration.Configured || !configuration.Connected ||
		configuration.SpreadsheetID != "sheet-123" || configuration.SpreadsheetName != "Shared budget" {
		t.Fatalf("selected configuration = %#v", configuration)
	}
	connection, err := sheetsService.ResolveConnection(context.Background(), "user-id")
	if err != nil {
		t.Fatalf("ResolveConnection() error = %v", err)
	}
	if connection.AccessToken != "sheets-access-token" || connection.SpreadsheetID != "sheet-123" {
		t.Fatalf("resolved MCP configuration = %#v", connection)
	}
	if tokenRequests < 1 {
		t.Fatal("expected service-account token exchange")
	}
	if err := sheetsService.Delete(context.Background(), "user-id"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	configuration, err = sheetsService.Get(context.Background(), "user-id")
	if err != nil || configuration.Configured || configuration.Connected {
		t.Fatalf("Get() after delete = %#v, err=%v", configuration, err)
	}
}

func TestNewServiceRejectsInvalidServiceAccountKey(t *testing.T) {
	service := NewService(&fakeGoogleSheetsRepository{}, []byte(strings.Repeat("x", 32)))
	_, err := service.Connect(context.Background(), "user-id", []byte(`{"type":"authorized_user"}`))
	if !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("Connect() error = %v, want ErrInvalidCredentials", err)
	}
}

func TestServiceRequiresAuthenticatedUser(t *testing.T) {
	appService := NewService(&fakeGoogleSheetsRepository{}, []byte(strings.Repeat("x", 32)))
	if _, err := appService.Get(context.Background(), " "); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("Get() error = %v, want ErrUserNotFound", err)
	}
	if _, err := appService.ResolveConnection(context.Background(), " "); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("ResolveConnection() error = %v, want ErrUserNotFound", err)
	}
}

func TestServiceKeepsCredentialsAndSelectionsIsolatedByUser(t *testing.T) {
	server := newGoogleSheetsTestServer(t)
	defer server.Close()
	repository := &fakeGoogleSheetsRepository{}
	sheetsService := NewService(repository, []byte(strings.Repeat("x", 32))).(*service)
	sheetsService.driveURL = server.URL + "/drive/v3/files"
	sheetsService.sheetsURL = server.URL + "/v4/spreadsheets/"

	for _, account := range []struct {
		userID string
		email  string
	}{
		{userID: "user-a", email: "alpha@example.iam.gserviceaccount.com"},
		{userID: "user-b", email: "beta@example.iam.gserviceaccount.com"},
	} {
		if _, err := sheetsService.Connect(
			context.Background(),
			account.userID,
			makeServiceAccountJSON(t, server.URL+"/token", account.email),
		); err != nil {
			t.Fatalf("Connect(%s) error = %v", account.userID, err)
		}
	}
	if _, err := sheetsService.SelectSpreadsheet(context.Background(), "user-a", "sheet-123"); err != nil {
		t.Fatalf("SelectSpreadsheet(user-a) error = %v", err)
	}
	configurationA, err := sheetsService.Get(context.Background(), "user-a")
	if err != nil {
		t.Fatalf("Get(user-a) error = %v", err)
	}
	configurationB, err := sheetsService.Get(context.Background(), "user-b")
	if err != nil {
		t.Fatalf("Get(user-b) error = %v", err)
	}
	if configurationA.ServiceAccountEmail != "alpha@example.iam.gserviceaccount.com" ||
		configurationB.ServiceAccountEmail != "beta@example.iam.gserviceaccount.com" {
		t.Fatalf("service account identities crossed users: A=%q B=%q",
			configurationA.ServiceAccountEmail, configurationB.ServiceAccountEmail)
	}
	if _, err := sheetsService.ResolveConnection(context.Background(), "user-b"); !errors.Is(err, domain.ErrSpreadsheetNotPicked) {
		t.Fatalf("ResolveConnection(user-b) error = %v, want no selected spreadsheet", err)
	}
	if err := sheetsService.Delete(context.Background(), "user-a"); err != nil {
		t.Fatalf("Delete(user-a) error = %v", err)
	}
	configurationB, err = sheetsService.Get(context.Background(), "user-b")
	if err != nil || !configurationB.Configured {
		t.Fatalf("Get(user-b) after user-a delete = %#v, err=%v", configurationB, err)
	}
}

func newGoogleSheetsTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/token":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"access_token":"test-access-token","token_type":"Bearer","expires_in":3600}`))
		case "/drive/v3/files":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"files":[{"id":"sheet-123","name":"Shared budget","mimeType":"application/vnd.google-apps.spreadsheet"}]}`))
		case "/drive/v3/files/sheet-123":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"id":"sheet-123","name":"Shared budget","mimeType":"application/vnd.google-apps.spreadsheet"}`))
		case "/v4/spreadsheets/sheet-123":
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"spreadsheetId":"sheet-123"}`))
		default:
			http.NotFound(writer, request)
		}
	}))
}

func makeServiceAccountJSON(t *testing.T, tokenURL, email string) []byte {
	t.Helper()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate test service-account key: %v", err)
	}
	privateKeyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		t.Fatalf("marshal test service-account key: %v", err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateKeyDER})
	credentials := struct {
		Type        string `json:"type"`
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}{
		Type:        "service_account",
		ClientEmail: email,
		PrivateKey:  string(key),
		TokenURI:    tokenURL,
	}
	data, err := json.Marshal(credentials)
	if err != nil {
		t.Fatalf("marshal test service-account JSON: %v", err)
	}
	return data
}
