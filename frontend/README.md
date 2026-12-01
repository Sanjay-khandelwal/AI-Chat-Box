# AI Chat Box frontend

React, TypeScript, and Vite frontend for the Go chat API.

## Run locally

Start the backend from `backend`:

```powershell
go run ./cmd/server
```

In another terminal, start the frontend:

```powershell
cd frontend
npm install
npm run dev
```

The Vite development server proxies `/api/*` to the backend port configured by
`SERVER_PORT` in `backend/.env` (default: `8080`). Set `VITE_API_BASE_URL` when
the API is hosted at a different base URL.

The backend CORS allowlist defaults to `http://localhost:5173` and
`http://127.0.0.1:5173`. Set `CORS_ALLOWED_ORIGINS` to a comma-separated list
of exact origins when hosting the frontend elsewhere; wildcard origins are not
accepted.

The app provides email/password registration and login. The backend stores
passwords as bcrypt hashes and authenticates users with an HttpOnly session
cookie. Set `AUTH_COOKIE_SECURE=true` when serving over HTTPS. Registration
does not include email verification or password recovery.

## Structure

- `src/app`: router and application shell
- `src/features/chat`: chat API, UI, models, and Zustand state
- `src/shared/api`: reusable HTTP and error handling
- `src/shared/components`: shared error UI

The chat UI uses `GET /conversations`, `POST /conversations`,
`GET /conversations/:id`, and `DELETE /conversations/:id` for its Recents list.
Messages stream via `POST /conversations/:id/messages/stream` using
Server-Sent Events. The backend loads prior messages by conversation ID; clients
do not submit their own history. `/chat` and `/chat/stream` remain available
for stateless clients.

Conversation data is held in a mutex-protected in-memory slice, capped at 30
conversations and 100 messages per conversation for each user. Account records,
sessions, and chat history are lost when the backend restarts, so users must
register again. This in-memory design is suitable for local development, not
durable production use. Uploaded files are processed in memory for the request
and are not retained; reattach a document when needed for a later conversation
turn. PDF, DOCX, TXT, and Markdown files are supported (up to four files, 8 MB
each). Extracted document text is sent to the configured LLM.
The combined extracted context is limited to 120,000 characters, and PDFs are
limited to 100 pages. Scanned PDFs without selectable text are not OCR-processed.
Responses include references to cited files and PDF pages:
`{ "reply": "...", "references": [{ "id": "D1", "name": "...", "location": "page 1" }] }`.
Assistant responses stream into separate cards for each Markdown heading; lists,
tables, links, and code blocks are rendered within those cards. Cited sources
appear in their own component below the response.

## Checks

```powershell
npm run lint
npm run build
```
