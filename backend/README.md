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

### Isolated code execution

Code blocks run only after the user selects **Run code**. The authenticated Go
API forwards source to the separate code-execution service, which runs it in a
reused Python, Node.js, or Go Docker container with networking disabled and
configured resource limits. All three containers start before the worker
accepts requests and are removed when it shuts down. Requests are queued and
executed one at a time; each run's processes and temporary files are cleared
before the next job. The execution service never evaluates source in the chat
server process.

Generate a random token in PowerShell:

```powershell
$rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
$bytes = New-Object byte[] 32
$rng.GetBytes($bytes)
$token = [Convert]::ToBase64String($bytes)
$rng.Dispose()
$token
```

Copy the printed value to `CODE_EXECUTION_API_TOKEN` in both
`backend/.env` and `code-execution-service/.env`. Create the latter from
`code-execution-service/.env.example`. Each service loads its own environment
file, so restart both processes after changing the token.
Keep the execution service bound to a private interface; the default is
`127.0.0.1:8090`. Requests are queued in memory and processed one at a time.
Images are pulled and the three language containers are started at worker
startup; they are reused by queued requests and removed when the worker shuts
down. Each run's bounded `tmpfs` workspace is cleared after execution and is
not stored in PostgreSQL. With Docker
Engine running, start the services in separate terminals. From the repository
root, run one command in each terminal:

```powershell
Set-Location .\code-execution-service
go run ./cmd/code-execution
```

If your terminal is already in `code-execution-service\cmd\code-execution`,
run `go run .` so Go includes the other files in that command package.

```powershell
Set-Location .\backend
go run ./cmd/server
```

The execution service is a standalone Go module in
`code-execution-service/`; the `backend/` module contains only the chat API.
The execution settings, limits, and container hardening are read from
`code-execution-service/code-execution.yaml`, shared by
the worker and authenticated backend proxy.
Execution output is temporary and is not stored in PostgreSQL.

### Image generation

Chat image generation uses Cloudflare Workers AI, independently from Gemini
text chat. Set `CLOUDFLARE_ACCOUNT_ID`, `CLOUDFLARE_API_TOKEN`, and
`CLOUDFLARE_IMAGE_MODEL=@cf/black-forest-labs/flux-1-schnell` in
`backend/.env`. The API token is only used by the Go backend and is never sent
to React. Cloudflare Workers AI usage is subject to the account's plan,
quotas, and pricing.

### Real-time voice assistant

The authenticated voice session uses the existing conversation service and
stores recognized speech and Gemini replies in PostgreSQL. The browser captures
16 kHz mono audio, groups it into completed speech segments using a silence
detector, and sends those segments over an authenticated WebSocket. Whisper
transcribes each completed segment; this does not claim word-by-word
transcription. Gemini response text streams into the conversation, and Piper
returns WAV audio for automatic playback. Starting to speak stops local
playback and cancels the active response.

The authenticated WebSocket is `GET /voice/ws`. It emits final transcripts,
streamed AI response chunks, audio responses, processing states, errors, and
session lifecycle events. Partial transcripts are not emitted because Whisper
only runs after VAD closes a speech segment.

For the full local stack, copy `.env.example` to the repository root `.env` and
`backend/.env.example` to `backend/.env`. Set `GEMINI_API_KEY` and
`GEMINI_MODEL` in `backend/.env`, and set the PostgreSQL password in the root
`.env` if you change the development default. Then run from the repository
root:

```powershell
docker compose up --build -d
```

Open `http://localhost:3000`. whisper.cpp uses the official
`ghcr.io/ggml-org/whisper.cpp:main` CPU-capable image and defaults to the
multilingual `base` model for English, Hindi, and Gujarati recognition. Model
files persist in the `whisper-models` volume.

Piper's official HTTP API is provided by `piper-tts[http]`, with
`POST /synthesize` accepting JSON such as `{"text":"Hello."}` and returning a
WAV file. Compose builds a local image from that official package because the
documented `rhasspy/wyoming-piper` image uses the Wyoming protocol rather than
the HTTP API. Compose downloads the Lessac, Amy, and Ryan English voice presets on startup
and stores them in the `piper-models` volume. In the chat composer, open the
voice settings control to choose a voice and play a preview; the choice is
saved in the browser and used for subsequent voice sessions. The authenticated
API exposes `GET /voice/options` and `POST /voice/preview`; live sessions send
the selected voice in the initial WebSocket message. `PIPER_VOICE` still sets
the default voice and may be changed to another voice from Piper's official
catalog (use the root `.env` for Compose). Piper runs with its CPU runtime.

For backend development outside Compose, `WHISPER_URL` defaults to
`http://127.0.0.1:8081` and `TTS_URL` to `http://127.0.0.1:5111`. Compose
overrides them with private service addresses. `AUDIO_MAX_SIZE` is a byte limit
(maximum 25 MiB), and `AUDIO_SAMPLE_RATE` configures the WebSocket audio format.
The existing one-shot transcription API remains available at
`POST /audio/transcriptions`.

### Unified MCP connections: PostgreSQL and Google Sheets

Users can save their own PostgreSQL connection from account settings. The
backend verifies the connection and stores the URL encrypted in the
`postgres_mcp_connections` table. It never returns a saved URL. PostgreSQL
tools remain read-only.

Each user connects Google Sheets from **MCP connections** by uploading their
Google Cloud service-account JSON key, then selecting a spreadsheet available
to that service account. The backend encrypts the key with
`MCP_ENCRYPTION_KEY`; it never returns the key after upload. A spreadsheet must
be shared with the service account's `client_email`. Sheets tools read A1 ranges
and can update or append literal values; formulas are not evaluated. Each
request is capped at 10,000 cells. In AI chat, writes are not executed until
the user reviews the exact operation and replies `CONFIRM` in a separate
message.

Set `MCP_ENCRYPTION_KEY` to the output of `openssl rand -base64 32`; keep it
stable because saved database URLs and uploaded Sheets keys use it. Set
`MCP_RESOLVER_KEY` to the output of `openssl rand -hex 32`, and set
`MCP_SERVER_URL` to the MCP service URL including `/mcp`. The MCP server uses
the same resolver key and a private backend URL such as
`https://<backend-host>/internal/mcp/resolve`. The old
`POSTGRES_MCP_ENCRYPTION_KEY`, `POSTGRES_MCP_RESOLVER_KEY`, and
`POSTGRES_MCP_SERVER_URL` names remain supported for existing deployments.

For each service account, enable both the Google Sheets API and Google Drive
API in its Cloud project. The app uses Drive's metadata-only scope to list
spreadsheets shared with the account and the Sheets scope to read and write
values. Upload the downloaded JSON key through the authenticated settings page;
the key is encrypted before it is stored. Never commit or share the JSON key.
Each user selects one spreadsheet from the picker after sharing it with the
service account's `client_email`. Google tools are restricted to that selected
spreadsheet.

Use **MCP client access** in account settings to create a server bearer token
for either or both connected providers. The raw token is shown only once; the
backend stores only its hash in `mcp_access_tokens`. Rotating or revoking this
token affects external MCP clients but does not disconnect the providers.
Legacy PostgreSQL connection tokens remain accepted for compatibility.

Gemini discovers the tools available for the authenticated user's connected
providers. The internal resolver returns only that user's configured
credentials and is authenticated by the private resolver key. External MCP
clients use the MCP client access token as a bearer token. Do not expose the
resolver endpoint publicly. Use HTTPS between services outside loopback
development, and restrict outbound connections to approved PostgreSQL
destinations; block cloud metadata and internal infrastructure endpoints
because database hosts are user-provided.
