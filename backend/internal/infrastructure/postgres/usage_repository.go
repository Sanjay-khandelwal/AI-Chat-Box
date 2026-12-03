package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	domain "ai-chat-box/internal/domain/usage"
	"ai-chat-box/internal/util"
)

const (
	creditUnitsPerCredit = domain.CreditUnitsPerCredit
	monthlyAllowance     = domain.MonthlyAllowanceCredits * creditUnitsPerCredit
)

type UsageRepository struct {
	database *sql.DB
}

var _ domain.Repository = (*UsageRepository)(nil)

func NewUsageRepository(database *sql.DB) *UsageRepository {
	return &UsageRepository{database: database}
}

func (repository *UsageRepository) Summary(
	ctx context.Context,
	userID string,
	now time.Time,
) (domain.Summary, error) {
	periodStart := monthStart(now)
	if err := ensurePeriod(ctx, repository.database, userID, periodStart); err != nil {
		return domain.Summary{}, err
	}

	var allowance, used, reserved int64
	if err := repository.database.QueryRowContext(ctx, `
		SELECT allowance_units, used_units, reserved_units
		FROM credit_periods
		WHERE user_id = $1 AND period_start = $2`,
		userID, periodStart,
	).Scan(&allowance, &used, &reserved); err != nil {
		return domain.Summary{}, fmt.Errorf("query credit period: %w", err)
	}

	summary := domain.Summary{
		PeriodStart: periodStart.Format("2006-01-02"),
		Allowance:   unitsToCredits(allowance),
		Used:        unitsToCredits(used),
		Reserved:    unitsToCredits(reserved),
		Remaining:   unitsToCredits(allowance - used - reserved),
		Entries:     make([]domain.Entry, 0),
	}
	if err := repository.database.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(input_tokens), 0), COALESCE(SUM(output_tokens), 0)
		FROM credit_usage
		WHERE user_id = $1 AND period_start = $2`,
		userID, periodStart,
	).Scan(&summary.InputTokens, &summary.OutputTokens); err != nil {
		return domain.Summary{}, fmt.Errorf("sum monthly token usage: %w", err)
	}
	rows, err := repository.database.QueryContext(ctx, `
		SELECT input_tokens, output_tokens, credit_units, model, created_at
		FROM credit_usage
		WHERE user_id = $1 AND period_start = $2
		ORDER BY created_at DESC, id DESC
		LIMIT 100`,
		userID, periodStart,
	)
	if err != nil {
		return domain.Summary{}, fmt.Errorf("query credit usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var entry domain.Entry
		var units int64
		if err := rows.Scan(
			&entry.InputTokens,
			&entry.OutputTokens,
			&units,
			&entry.Model,
			&entry.CreatedAt,
		); err != nil {
			return domain.Summary{}, fmt.Errorf("scan credit usage: %w", err)
		}
		entry.Credits = unitsToCredits(units)
		summary.Entries = append(summary.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return domain.Summary{}, fmt.Errorf("iterate credit usage: %w", err)
	}
	return summary, nil
}

func (repository *UsageRepository) Reserve(
	ctx context.Context,
	userID string,
	inputTokens int64,
	outputTokens int64,
	now time.Time,
) (domain.Reservation, error) {
	if inputTokens > int64(^uint64(0)>>1)-outputTokens {
		return domain.Reservation{}, errors.New("usage token count overflow")
	}
	units := inputTokens + outputTokens
	periodStart := monthStart(now)
	var reservationID string

	err := util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		if err := ensurePeriod(ctx, tx, userID, periodStart); err != nil {
			return err
		}
		var allowance, used, reserved int64
		if err := tx.QueryRowContext(ctx, `
			SELECT allowance_units, used_units, reserved_units
			FROM credit_periods
			WHERE user_id = $1 AND period_start = $2
			FOR UPDATE`,
			userID, periodStart,
		).Scan(&allowance, &used, &reserved); err != nil {
			return fmt.Errorf("lock credit period: %w", err)
		}
		if units > allowance-used-reserved {
			return domain.ErrInsufficientCredits
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_periods
			SET reserved_units = reserved_units + $1
			WHERE user_id = $2 AND period_start = $3`,
			units, userID, periodStart,
		); err != nil {
			return fmt.Errorf("reserve credit units: %w", err)
		}
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO credit_reservations
				(user_id, period_start, input_tokens, output_tokens)
			VALUES ($1, $2, $3, $4)
			RETURNING id`,
			userID, periodStart, inputTokens, outputTokens,
		).Scan(&reservationID); err != nil {
			return fmt.Errorf("insert credit reservation: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Reservation{}, fmt.Errorf("reserve credit balance: %w", err)
	}
	return domain.Reservation{ID: reservationID}, nil
}

func (repository *UsageRepository) Extend(
	ctx context.Context,
	reservation domain.Reservation,
	additionalInput int64,
	additionalOutput int64,
) error {
	if additionalInput < 0 || additionalOutput < 0 ||
		additionalInput > int64(^uint64(0)>>1)-additionalOutput ||
		additionalInput+additionalOutput == 0 {
		return errors.New("usage reservation extension is invalid")
	}
	return util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		var userID string
		var periodStart time.Time
		var reservedInput, reservedOutput int64
		var state string
		if err := tx.QueryRowContext(ctx, `
			SELECT user_id, period_start, input_tokens, output_tokens, state
			FROM credit_reservations
			WHERE id = $1
			FOR UPDATE`,
			reservation.ID,
		).Scan(&userID, &periodStart, &reservedInput, &reservedOutput, &state); err != nil {
			return fmt.Errorf("load credit reservation: %w", err)
		}
		if state != "pending" {
			return fmt.Errorf("credit reservation is %s, not pending", state)
		}
		if reservedInput > int64(^uint64(0)>>1)-additionalInput ||
			reservedOutput > int64(^uint64(0)>>1)-additionalOutput {
			return errors.New("usage reservation extension overflow")
		}
		additionalUnits := additionalInput + additionalOutput
		var allowance, used, reserved int64
		if err := tx.QueryRowContext(ctx, `
			SELECT allowance_units, used_units, reserved_units
			FROM credit_periods
			WHERE user_id = $1 AND period_start = $2
			FOR UPDATE`,
			userID, periodStart,
		).Scan(&allowance, &used, &reserved); err != nil {
			return fmt.Errorf("lock credit period: %w", err)
		}
		if additionalUnits > allowance-used-reserved {
			return domain.ErrInsufficientCredits
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_periods
			SET reserved_units = reserved_units + $1
			WHERE user_id = $2 AND period_start = $3`,
			additionalUnits, userID, periodStart,
		); err != nil {
			return fmt.Errorf("extend reserved credit units: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_reservations
			SET input_tokens = input_tokens + $1,
			    output_tokens = output_tokens + $2
			WHERE id = $3`,
			additionalInput, additionalOutput, reservation.ID,
		); err != nil {
			return fmt.Errorf("extend credit reservation: %w", err)
		}
		return nil
	})
}

func (repository *UsageRepository) Settle(
	ctx context.Context,
	reservation domain.Reservation,
	inputTokens int64,
	outputTokens int64,
	model string,
) error {
	return util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		var userID string
		var periodStart time.Time
		var reservedInput, reservedOutput int64
		var state string
		if err := tx.QueryRowContext(ctx, `
			SELECT user_id, period_start, input_tokens, output_tokens, state
			FROM credit_reservations
			WHERE id = $1
			FOR UPDATE`,
			reservation.ID,
		).Scan(&userID, &periodStart, &reservedInput, &reservedOutput, &state); err != nil {
			return fmt.Errorf("load credit reservation: %w", err)
		}
		if state != "pending" {
			return fmt.Errorf("credit reservation is %s, not pending", state)
		}
		if inputTokens > reservedInput || outputTokens > reservedOutput {
			return errors.New("actual token usage exceeded its reservation")
		}
		units := inputTokens + outputTokens
		reservedUnits := reservedInput + reservedOutput
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_periods
			SET reserved_units = reserved_units - $1,
			    used_units = used_units + $2
			WHERE user_id = $3 AND period_start = $4`,
			reservedUnits, units, userID, periodStart,
		); err != nil {
			return fmt.Errorf("settle credit period: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO credit_usage
				(reservation_id, user_id, period_start, input_tokens, output_tokens, credit_units, model)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			reservation.ID, userID, periodStart, inputTokens, outputTokens, units, model,
		); err != nil {
			return fmt.Errorf("insert credit usage record: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_reservations SET state = 'settled' WHERE id = $1`,
			reservation.ID,
		); err != nil {
			return fmt.Errorf("complete credit reservation: %w", err)
		}
		return nil
	})
}

func (repository *UsageRepository) Release(ctx context.Context, reservation domain.Reservation) error {
	return util.Transaction(ctx, repository.database, func(tx *sql.Tx) error {
		var userID string
		var periodStart time.Time
		var inputTokens, outputTokens int64
		var state string
		if err := tx.QueryRowContext(ctx, `
			SELECT user_id, period_start, input_tokens, output_tokens, state
			FROM credit_reservations
			WHERE id = $1
			FOR UPDATE`,
			reservation.ID,
		).Scan(&userID, &periodStart, &inputTokens, &outputTokens, &state); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("load credit reservation: %w", err)
		}
		if state != "pending" {
			return nil
		}
		units := inputTokens + outputTokens
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_periods SET reserved_units = reserved_units - $1
			WHERE user_id = $2 AND period_start = $3`,
			units, userID, periodStart,
		); err != nil {
			return fmt.Errorf("release credit units: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE credit_reservations SET state = 'released' WHERE id = $1`,
			reservation.ID,
		); err != nil {
			return fmt.Errorf("release credit reservation: %w", err)
		}
		return nil
	})
}

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func ensurePeriod(
	ctx context.Context,
	executor sqlExecutor,
	userID string,
	periodStart time.Time,
) error {
	_, err := executor.ExecContext(ctx, `
		INSERT INTO credit_periods (user_id, period_start, allowance_units)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, period_start) DO NOTHING`,
		userID, periodStart, monthlyAllowance,
	)
	if err != nil {
		return fmt.Errorf("create monthly credit period: %w", err)
	}
	return nil
}

func monthStart(now time.Time) time.Time {
	utc := now.UTC()
	return time.Date(utc.Year(), utc.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func unitsToCredits(units int64) float64 {
	return float64(units) / creditUnitsPerCredit
}
