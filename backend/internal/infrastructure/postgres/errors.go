package postgres

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

func isPostgresConstraint(err error, code, constraint string) bool {
	var postgresError *pgconn.PgError
	return errors.As(err, &postgresError) &&
		postgresError.Code == code &&
		postgresError.ConstraintName == constraint
}
