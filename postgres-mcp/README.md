# PostgreSQL MCP server

The server exposes read-only PostgreSQL tools: `list_tables`,
`describe_table`, and `query`. Queries are restricted to one `SELECT`
statement, run in a read-only transaction, limited to 100 rows, and timed out
after 10 seconds.

## Local VS Code use

The workspace MCP configuration starts the server over stdio and prompts each
local user for their own PostgreSQL URL. The URL is provided to that user's
server process; it is not read from `postgres-mcp/.env`.

## Streamable HTTP

Set `MCP_TRANSPORT=streamable-http` explicitly in `.env` to serve MCP at `/mcp`.
There is no default transport mode. Each request
from an external MCP client supplies the user's bearer token. The AI Chat Box
backend can also call this endpoint with the authenticated user ID and the
private resolver key. The MCP service resolves the identity through the
backend, opens that user's encrypted database connection, and closes the pool
after the request. `/healthz` is a liveness check.

Configure `MCP_RESOLVER_URL` with the backend's internal connection-resolver
endpoint and set `MCP_RESOLVER_KEY` to the same secret as
`POSTGRES_MCP_RESOLVER_KEY` in the backend. The MCP service does not use a
server-wide `DATABASE_URL` in HTTP mode. Use HTTPS between services except for
loopback local development, and terminate public TLS at a reverse proxy.

`DATABASE_URL` is only used for local stdio mode. For HTTP mode, do not put a
user database URL in `.env`; each signed-in user saves their own connection in
AI Chat Box settings. The server loads `.env` from its working directory and,
when started from a subdirectory, also checks the Go module root. Environment
variables override values from `.env`.

### Run the HTTP server locally (PowerShell)

Start the backend first on port 8080. Configure its `POSTGRES_MCP_*` values in
`backend/.env`, including `POSTGRES_MCP_SERVER_URL=http://127.0.0.1:18081/mcp`.
Create `postgres-mcp/.env` from `.env.example` if it does not exist, then set
`MCP_RESOLVER_KEY` to the same secret as the backend's
`POSTGRES_MCP_RESOLVER_KEY`.

```powershell
Set-Location 'D:\AI Chat Box\postgres-mcp'
go run .\cmd\server
```

After the MCP server is running, each signed-in user saves their own database
connection in settings; Gemini can then use the read-only MCP tools
(`list_tables`, `describe_table`, and `query`) for that user's chats.
