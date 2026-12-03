-- +goose Up
CREATE TABLE google_sheets_service_accounts (
    user_id UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    credentials_ciphertext BYTEA NOT NULL,
    service_account_email TEXT NOT NULL,
    spreadsheet_id TEXT,
    spreadsheet_name TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS google_sheets_service_accounts;
