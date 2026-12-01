-- +goose Up
ALTER TABLE users
    ALTER COLUMN id SET DEFAULT gen_random_uuid();

ALTER TABLE conversations
    ALTER COLUMN id SET DEFAULT gen_random_uuid();

ALTER TABLE messages
    ALTER COLUMN id SET DEFAULT gen_random_uuid();

-- +goose Down
ALTER TABLE messages
    ALTER COLUMN id DROP DEFAULT;

ALTER TABLE conversations
    ALTER COLUMN id DROP DEFAULT;

ALTER TABLE users
    ALTER COLUMN id DROP DEFAULT;
