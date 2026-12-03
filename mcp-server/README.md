# AI Chat Box MCP server

The unified MCP server exposes provider-specific tools:

- PostgreSQL: `list_tables`, `describe_table`, and read-only `query`.
- Google Sheets: `list_worksheets`, `get_sheet_data`, `search_sheet_rows`,
  `append_sheet_rows`, and `update_sheet_cells`.

PostgreSQL queries remain limited to one `SELECT`, run in a read-only
transaction, capped at 100 rows, and timed out after 10 seconds. Sheets reads
and writes are capped at 10,000 cells per operation. Worksheet discovery,
reading, searching, and writing are restricted to the authenticated user's
selected spreadsheet. HTTP-mode requests use
the authenticated user's selected spreadsheet and service-account credentials;
the spreadsheet must be shared with that user's service account.

## Local VS Code use

The workspace MCP configuration starts this module over stdio and prompts for
the local user's PostgreSQL URL. Google Sheets access is provided in HTTP mode
through the authenticated user's encrypted service-account key and selected
spreadsheet; keys are not put in the local MCP configuration.

## Streamable HTTP

Set `MCP_TRANSPORT=streamable-http` to serve MCP at `/mcp`. each external
client supplies that user's MCP bearer token. AI Chat Box can also make
internal requests using the authenticated user ID and private resolver key.
The resolver returns that user's PostgreSQL connection and selected Google
spreadsheet with a short-lived access token. PostgreSQL pools are closed after
each request. `/healthz` is a liveness check.

Set `MCP_RESOLVER_URL` to the backend's
`/internal/mcp/resolve` endpoint and `MCP_RESOLVER_KEY` to the same value as
`MCP_RESOLVER_KEY` in the backend. The MCP service does not use a server-wide
`DATABASE_URL` in HTTP mode. Keep the resolver private, use HTTPS between
services outside loopback development, and terminate public TLS at a reverse
proxy.

`DATABASE_URL` is used only in local stdio mode. The MCP process loads `.env`
from its working directory and, when started below the module root, also
checks the module root. Environment variables override `.env` values.

### Run the HTTP server locally (PowerShell)

Configure the backend MCP settings as described in
`backend/README.md`. Set `MCP_SERVER_URL` to
`http://127.0.0.1:18081/mcp` and configure `mcp-server/.env` from
`.env.example`, matching the resolver key.

```powershell
Set-Location 'D:\AI Chat Box\mcp-server'
go run .\cmd\server
```

In AI Chat Box, connect PostgreSQL and/or upload a Google service-account key
and select a spreadsheet from **MCP connections**. Gemini receives only the
tools for providers connected by that user. Each Google Sheets write is shown
to the user for review and executes only after the user replies exactly
`CONFIRM` in a separate message. External MCP clients receive destructive-tool
annotations and should request user confirmation before writes.
