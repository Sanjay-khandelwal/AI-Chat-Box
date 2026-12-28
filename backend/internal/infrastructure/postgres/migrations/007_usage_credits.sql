-- +goose Up
CREATE TABLE credit_periods (
    user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    period_start DATE NOT NULL,
    allowance_units BIGINT NOT NULL DEFAULT 500000,
    used_units BIGINT NOT NULL DEFAULT 0,
    reserved_units BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY (user_id, period_start),
    CONSTRAINT credit_periods_nonnegative CHECK (
        allowance_units >= 0 AND used_units >= 0 AND reserved_units >= 0
    ),
    CONSTRAINT credit_periods_within_allowance CHECK (
        used_units + reserved_units <= allowance_units
    )
);

CREATE TABLE credit_reservations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    period_start DATE NOT NULL,
    input_tokens BIGINT NOT NULL,
    output_tokens BIGINT NOT NULL,
    state TEXT NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'settled', 'released')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, period_start)
        REFERENCES credit_periods (user_id, period_start) ON DELETE CASCADE,
    CHECK (input_tokens >= 0 AND output_tokens >= 0)
);

CREATE INDEX credit_reservations_pending_idx
    ON credit_reservations (created_at)
    WHERE state = 'pending';

CREATE TABLE credit_usage (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reservation_id UUID NOT NULL UNIQUE REFERENCES credit_reservations (id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    period_start DATE NOT NULL,
    input_tokens BIGINT NOT NULL,
    output_tokens BIGINT NOT NULL,
    credit_units BIGINT NOT NULL,
    model TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (user_id, period_start)
        REFERENCES credit_periods (user_id, period_start) ON DELETE CASCADE,
    CHECK (input_tokens >= 0 AND output_tokens >= 0 AND credit_units >= 0)
);

CREATE INDEX credit_usage_user_period_idx
    ON credit_usage (user_id, period_start, created_at DESC);

-- +goose Down
DROP TABLE credit_usage;
DROP TABLE credit_reservations;
DROP TABLE credit_periods;
