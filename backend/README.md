# Backend

## PostgreSQL with pgvector

Start the local PostgreSQL 17 + pgvector container from the repository root:

```powershell
docker compose up -d postgres
docker compose ps
```

The container exposes port `5434`, so it does not interfere with PostgreSQL
already using port `5432` or another service on `5433`. The default local-only password is
`dev-postgres-password`; configure `POSTGRES_PASSWORD` in the repository-root
`.env` file and keep it in sync with `DATABASE_URL` in `backend/.env` if you
change it. Do not use the development password outside local development.

Run the backend from `backend` as usual:

```powershell
go run ./cmd/server
```

The server applies embedded Goose migrations at startup. They enable pgvector
and create the per-user document chunk table and cosine HNSW index. New
migrations belong in `internal/infrastructure/postgres/migrations` and must
include Goose `Up` and `Down` sections.

The migrations create users, sessions, conversations, and messages, with
PostgreSQL generating UUIDs for users, conversations, and messages. Auth and
conversation repositories use PostgreSQL and scope history queries to the
authenticated user. The reusable `internal/util.Transaction` helper keeps
related writes atomic. History is account-scoped; folders are not currently
part of the data model.

For vector retrieval, install and enable the PostgreSQL `pgvector` extension.
The migrations create the `document_chunks` table and cosine HNSW index after
running `CREATE EXTENSION IF NOT EXISTS vector`.

Uploaded document chunks and their embeddings are stored per authenticated
user. Conversation chats search that user's stored chunks even when the new
message has no attachment; only the most relevant chunks are sent as context.
Files uploaded before vector persistence was enabled cannot be recovered from
conversation history and need to be uploaded again.

The PostgreSQL integration test runs when `TEST_DATABASE_URL` points to a
disposable PostgreSQL database. It checks migration idempotency and persisted
auth and conversation operations.
