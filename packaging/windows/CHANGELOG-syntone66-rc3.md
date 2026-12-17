# v0.1.15-syntone.6.6-rc3 (Windows x64 candidate; not formally released)

## RC3 fixes

- MCP configuration now displays the endpoint using the browser's public origin, so HTTPS deployments show `https://…/mcp` even when the application sits behind a TLS-terminating proxy.
- MCP system-info endpoint generation now trusts `Forwarded` and `X-Forwarded-*` only when the direct remote peer matches an explicitly configured `server.trusted_proxies` IP or CIDR. Untrusted, malformed, duplicate, and multi-hop forwarded values cannot override the request's scheme or host. The default trusts no proxy.
- Permission catalog entries now serialize list fields as arrays rather than `null`, and the role editor accepts legacy or partial catalog responses with absent or null `mcp_tools` metadata. This prevents an uncaught role-page render exception that left the URL changed while the visible page remained stale.
- Added Go tests for direct HTTP/HTTPS, trusted proxy HTTPS metadata, spoofed untrusted headers, malformed multi-hop metadata, proxy configuration validation, and non-null catalog arrays. Added Playwright regression coverage for role-to-business-knowledge navigation with a null MCP tools field and MCP endpoint display from the browser origin.

## Compatibility and deployment notes

- The MCP route, REST/MCP authentication, RBAC semantics, Streamable HTTP protocol, database schema, and API key credentials are unchanged. RC3 adds no SQLite migration.
- Proxy forwarding headers are ignored by default. For the system MCP-info endpoint to reflect an external proxy URL, configure only the direct TCP peer(s) seen by the Go process under `server.trusted_proxies` or `FAUCET_SERVER_TRUSTED_PROXIES`. Ensure the trusted proxy overwrites or strips client-supplied forwarding headers.
- The browser-facing MCP configuration page independently uses its current origin and does not depend on proxy header configuration.

This is an installable review candidate only. It has not been tagged, published as a formal GitHub release, or deployed to production.
