# Backend

## PostgreSQL

Set `DATABASE_URL` to a PostgreSQL connection URL, for example:

```text
postgres://postgres:password@localhost:5432/ai_chat_box?sslmode=disable
```

The server opens and verifies the database connection, then applies embedded
Goose migrations before starting HTTP handlers. New migrations belong in
`internal/infrastructure/postgres/migrations` and must include Goose `Up` and
`Down` sections.

The migrations create users, sessions, conversations, and messages, with
PostgreSQL generating UUIDs for users, conversations, and messages. Auth and
conversation repositories use PostgreSQL and scope history queries to the
authenticated user. The reusable `internal/util.Transaction` helper keeps
related writes atomic. History is account-scoped; folders are not currently
part of the data model.

The PostgreSQL integration test runs when `TEST_DATABASE_URL` points to a
disposable PostgreSQL database. It checks migration idempotency and persisted
auth and conversation operations.
