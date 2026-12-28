package util

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func Transaction(ctx context.Context, database *sql.DB, operation func(*sql.Tx) error) error {
	if ctx == nil {
		return errors.New("transaction context is nil")
	}
	if database == nil {
		return errors.New("transaction database is nil")
	}
	if operation == nil {
		return errors.New("transaction operation is nil")
	}

	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	if err := operation(tx); err != nil {
		return rollback(tx, fmt.Errorf("run transaction operation: %w", err))
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func rollback(tx *sql.Tx, cause error) error {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		return errors.Join(cause, fmt.Errorf("rollback transaction: %w", err))
	}
	return cause
}
