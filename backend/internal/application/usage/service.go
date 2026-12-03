package usage

import (
	"context"
	"errors"
	"fmt"
	"time"

	domain "ai-chat-box/internal/domain/usage"
)

type Service interface {
	Summary(context.Context, string) (domain.Summary, error)
	Reserve(context.Context, string, int64, int64) (domain.Reservation, error)
	Extend(context.Context, domain.Reservation, int64, int64) error
	Settle(context.Context, domain.Reservation, int64, int64, string) error
	Release(context.Context, domain.Reservation) error
}

type service struct {
	repository domain.Repository
	now        func() time.Time
}

var _ Service = (*service)(nil)

func NewService(repository domain.Repository) Service {
	return &service{repository: repository, now: time.Now}
}

func (service *service) Summary(ctx context.Context, userID string) (domain.Summary, error) {
	if userID == "" {
		return domain.Summary{}, errors.New("usage owner is required")
	}
	summary, err := service.repository.Summary(ctx, userID, service.now().UTC())
	if err != nil {
		return domain.Summary{}, fmt.Errorf("load usage summary: %w", err)
	}
	return summary, nil
}

func (service *service) Reserve(
	ctx context.Context,
	userID string,
	inputTokens int64,
	outputTokens int64,
) (domain.Reservation, error) {
	if userID == "" || inputTokens < 0 || outputTokens < 0 ||
		inputTokens > int64(^uint64(0)>>1)-outputTokens || inputTokens+outputTokens == 0 {
		return domain.Reservation{}, errors.New("usage reservation is invalid")
	}
	reservation, err := service.repository.Reserve(
		ctx, userID, inputTokens, outputTokens, service.now().UTC(),
	)
	if err != nil {
		return domain.Reservation{}, fmt.Errorf("reserve usage credits: %w", err)
	}
	return reservation, nil
}

func (service *service) Settle(
	ctx context.Context,
	reservation domain.Reservation,
	inputTokens int64,
	outputTokens int64,
	model string,
) error {
	if reservation.ID == "" || inputTokens < 0 || outputTokens < 0 {
		return errors.New("usage settlement is invalid")
	}
	if err := service.repository.Settle(ctx, reservation, inputTokens, outputTokens, model); err != nil {
		return fmt.Errorf("settle usage credits: %w", err)
	}
	return nil
}

func (service *service) Extend(
	ctx context.Context,
	reservation domain.Reservation,
	inputTokens int64,
	outputTokens int64,
) error {
	if reservation.ID == "" || inputTokens < 0 || outputTokens < 0 ||
		inputTokens > int64(^uint64(0)>>1)-outputTokens || inputTokens+outputTokens == 0 {
		return errors.New("usage reservation extension is invalid")
	}
	if err := service.repository.Extend(ctx, reservation, inputTokens, outputTokens); err != nil {
		return fmt.Errorf("extend usage reservation: %w", err)
	}
	return nil
}

func (service *service) Release(ctx context.Context, reservation domain.Reservation) error {
	if reservation.ID == "" {
		return nil
	}
	if err := service.repository.Release(ctx, reservation); err != nil {
		return fmt.Errorf("release usage reservation: %w", err)
	}
	return nil
}
