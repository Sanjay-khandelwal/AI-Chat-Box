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
and create the per-conversation document chunk table and cosine HNSW index.
New migrations belong in `internal/infrastructure/postgres/migrations` and
must include Goose `Up` and `Down` sections.

The migrations create users, sessions, conversations, and messages, with
PostgreSQL generating UUIDs for users, conversations, and messages. Auth and
conversation repositories use PostgreSQL and scope history queries to the
authenticated user. The reusable `internal/util.Transaction` helper keeps
related writes atomic. History is account-scoped; folders are not currently
part of the data model.

For an external PostgreSQL server, install the `pgvector` extension before
running the backend migrations.

Uploaded document chunks and their embeddings are stored per authenticated
owner, so the owner's chats can search the same document collection. Chat
history remains isolated by conversation. Files uploaded before vector
persistence was enabled cannot be recovered from conversation history and
need to be uploaded again.

RAG splits extracted text into 600-character chunks with 80-character
overlap. Retrieval combines pgvector similarity with PostgreSQL full-text
keyword matches and sends at most three chunks (up to 1,800 characters) to
the LLM. This helps exact terms and identifiers rank alongside semantically
related passages while keeping context small.

Each account gets 50 credits per UTC calendar month. Input and output are
charged separately at 0.1 credits per 1,000 provider-counted tokens. Input
counts only the complete chat-generation prompt; document and query embedding
tokens are excluded from user credit usage. Generation reserves prompt tokens
plus the 8,192-token output limit before calling Gemini, then settles against
actual usage. PostgreSQL stores reservations and usage records; authenticated
clients can read the balance and latest 100 usage entries from `GET /usage`.

Authenticated users can manage additional account-specific system instructions
with `GET /settings/system-prompt` and `PUT /settings/system-prompt`. The PUT
body is `{"systemPrompt":"..."}`; an empty string resets to the built-in prompt.
The value is limited to 12,000 characters and is added to the built-in
instructions for that user's chat requests.

The PostgreSQL integration test runs when `TEST_DATABASE_URL` points to a
disposable PostgreSQL database. It checks migration idempotency and persisted
auth and conversation operations.

### User PostgreSQL MCP connections

Users can save their own PostgreSQL connection from account settings. The
backend verifies the connection and stores the URL encrypted in the
`postgres_mcp_connections` table. It never returns a saved URL. Each user gets
a bearer token for MCP access; only its hash is stored, and the token is shown
once when created or rotated.

In `backend/.env`, set `POSTGRES_MCP_ENCRYPTION_KEY` to the output of
`openssl rand -base64 32`, `POSTGRES_MCP_RESOLVER_KEY` to the output of
`openssl rand -hex 32`, and `POSTGRES_MCP_SERVER_URL` to the public MCP URL
shown to users, including its `/mcp` path. The endpoint must be reachable by
both the backend and external MCP clients. The encryption key must remain
stable; changing it requires re-encrypting all saved connection URLs.

Configure the `postgres-mcp` service with `MCP_RESOLVER_URL` pointing to
`https://<backend-host>/internal/postgres-mcp/resolve` and set
`MCP_RESOLVER_KEY` to the exact same value as
`POSTGRES_MCP_RESOLVER_KEY`. Gemini chat discovers the MCP tools for a
connected account and calls them through the same Streamable HTTP service.
The backend supplies the authenticated user ID over the private
resolver-key-authenticated route; it does not store or reuse the user's
one-time MCP bearer token. External MCP clients use that per-user bearer token.
The HTTP service does not use a global user `DATABASE_URL`. Keep the resolver
endpoint private to the MCP service, use HTTPS for service-to-service traffic
outside loopback development, and restrict outbound connections to approved
PostgreSQL destinations. Block cloud metadata and internal infrastructure
endpoints because users choose their database hosts.
