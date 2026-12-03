package usage

import (
	"context"
	"errors"
	"time"
)

var ErrInsufficientCredits = errors.New("insufficient credits")

const (
	MonthlyAllowanceCredits = 50
	CreditUnitsPerCredit    = 10_000
	MaxOutputTokens         = 8192
)

type Reservation struct {
	ID string
}

type Entry struct {
	InputTokens  int64
	OutputTokens int64
	Credits      float64
	Model        string
	CreatedAt    time.Time
}

type Summary struct {
	PeriodStart  string
	Allowance    float64
	Used         float64
	Reserved     float64
	Remaining    float64
	InputTokens  int64
	OutputTokens int64
	Entries      []Entry
}

type Repository interface {
	Summary(context.Context, string, time.Time) (Summary, error)
	Reserve(context.Context, string, int64, int64, time.Time) (Reservation, error)
	Extend(context.Context, Reservation, int64, int64) error
	Settle(context.Context, Reservation, int64, int64, string) error
	Release(context.Context, Reservation) error
}
