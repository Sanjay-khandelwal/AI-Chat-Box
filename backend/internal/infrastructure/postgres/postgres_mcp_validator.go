package postgres

import (
	"context"
	"fmt"
	"time"
)

type PostgresMCPConnectionValidator struct{}

func NewPostgresMCPConnectionValidator() PostgresMCPConnectionValidator {
	return PostgresMCPConnectionValidator{}
}

func (PostgresMCPConnectionValidator) Validate(ctx context.Context, connectionURL string) error {
	validationContext, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	database, err := Open(validationContext, connectionURL)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	if err := database.Close(); err != nil {
		return fmt.Errorf("close PostgreSQL validation connection: %w", err)
	}
	return nil
}
