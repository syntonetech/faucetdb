# v0.1.15-syntone.1

- Require a single valid API key on every MCP HTTP request; reject admin JWTs
  and conflicting credential headers.
- Enforce MCP route, body-size, Origin, CORS, and generic error boundaries.
- Keep authorization per request and apply current API key and role state.
- Upgrade Go and dependencies; migrate Snowflake to the fixed v2 driver line.
- Move the admin MCP settings page to `/mcp-config`.
- Keep the Windows stdin-to-NUL launcher workaround for modernc's no-console
  initialization behavior.
- Add a Windows test cleanup fix for SQLite temporary files.
