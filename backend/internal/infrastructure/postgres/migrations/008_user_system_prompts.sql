-- +goose Up
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS system_prompt TEXT NOT NULL DEFAULT '';

ALTER TABLE users
    ADD CONSTRAINT users_system_prompt_length
    CHECK (char_length(system_prompt) <= 12000);

-- +goose Down
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_system_prompt_length;
ALTER TABLE users DROP COLUMN IF EXISTS system_prompt;
