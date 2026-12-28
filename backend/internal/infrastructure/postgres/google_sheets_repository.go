package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	domain "ai-chat-box/internal/domain/googlesheets"
)

type GoogleSheetsRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*GoogleSheetsRepository)(nil)

func NewGoogleSheetsRepository(database *sql.DB) *GoogleSheetsRepository {
	return &GoogleSheetsRepository{database: database}
}

func (repository *GoogleSheetsRepository) SaveCredentials(
	ctx context.Context,
	userID string,
	ciphertext []byte,
	email string,
) error {
	if _, err := repository.database.ExecContext(ctx, `
		INSERT INTO google_sheets_service_accounts
			(user_id, credentials_ciphertext, service_account_email)
		VALUES ($1::uuid, $2, $3)
		ON CONFLICT (user_id) DO UPDATE
		SET credentials_ciphertext = EXCLUDED.credentials_ciphertext,
		    service_account_email = EXCLUDED.service_account_email,
		    spreadsheet_id = NULL,
		    spreadsheet_name = NULL,
		    updated_at = NOW()`,
		userID, ciphertext, email,
	); err != nil {
		return fmt.Errorf("save encrypted Google service-account key: %w", err)
	}
	return nil
}

func (repository *GoogleSheetsRepository) Get(
	ctx context.Context,
	userID string,
) (domain.Configuration, error) {
	var configuration domain.Configuration
	var spreadsheetID, spreadsheetName sql.NullString
	err := repository.database.QueryRowContext(ctx, `
		SELECT service_account_email, spreadsheet_id, spreadsheet_name
		FROM google_sheets_service_accounts
		WHERE user_id = $1::uuid`,
		userID,
	).Scan(&configuration.ServiceAccountEmail, &spreadsheetID, &spreadsheetName)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Configuration{}, nil
	}
	if err != nil {
		return domain.Configuration{}, fmt.Errorf("load Google Sheets settings: %w", err)
	}
	configuration.Configured = true
	configuration.SpreadsheetID = spreadsheetID.String
	configuration.SpreadsheetName = spreadsheetName.String
	configuration.Connected = configuration.SpreadsheetID != ""
	return configuration, nil
}

func (repository *GoogleSheetsRepository) ResolveCredentials(
	ctx context.Context,
	userID string,
) ([]byte, error) {
	var ciphertext []byte
	err := repository.database.QueryRowContext(ctx, `
		SELECT credentials_ciphertext
		FROM google_sheets_service_accounts
		WHERE user_id = $1::uuid`,
		userID,
	).Scan(&ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotConnected
	}
	if err != nil {
		return nil, fmt.Errorf("resolve Google service-account key: %w", err)
	}
	return ciphertext, nil
}

func (repository *GoogleSheetsRepository) SaveSpreadsheet(
	ctx context.Context,
	userID string,
	spreadsheetID string,
	spreadsheetName string,
) error {
	result, err := repository.database.ExecContext(ctx, `
		UPDATE google_sheets_service_accounts
		SET spreadsheet_id = $2,
		    spreadsheet_name = $3,
		    updated_at = NOW()
		WHERE user_id = $1::uuid`,
		userID, spreadsheetID, spreadsheetName,
	)
	if err != nil {
		return fmt.Errorf("save selected Google spreadsheet: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check selected Google spreadsheet save: %w", err)
	}
	if affected == 0 {
		return domain.ErrNotConnected
	}
	return nil
}

func (repository *GoogleSheetsRepository) Delete(ctx context.Context, userID string) error {
	if _, err := repository.database.ExecContext(ctx, `
		DELETE FROM google_sheets_service_accounts WHERE user_id = $1::uuid`,
		userID,
	); err != nil {
		return fmt.Errorf("disconnect Google Sheets: %w", err)
	}
	return nil
}
