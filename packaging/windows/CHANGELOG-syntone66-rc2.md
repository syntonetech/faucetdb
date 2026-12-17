# v0.1.15-syntone.6.6-rc2 (Windows x64 candidate; not formally released)

## RC2 fix

- Added a shared Go HTTP SPA history fallback for browser document navigations. Frontend history paths now receive the embedded `index.html`, including `/business-knowledge`, so the client router can render the registered page after direct navigation or refresh.
- Kept missing static files as 404 responses and excluded REST/API, MCP, health/readiness, OpenAPI, and dynamic service API paths from the fallback.
- Added Go router and Playwright coverage for direct page loads, navigation, refresh, editor modal refresh, unknown frontend routes, missing assets, REST, MCP, and health endpoints.

## Inherited from RC1

- Added a code-owned, bilingual Permission Catalog that maps business capabilities to the existing component and verb rules.
- Added a compact data-source permission matrix with search, details, exact rule display, and preserved custom rules. Unknown and legacy rules remain visible and continue to apply.
- Added role comparison, copy, key counts, change previews, source and MCP-tool impact summaries, and confirmation for access expansion or reduction.
- Added optimistic role revisions and non-secret audit snapshots for role and API-key authorization changes.
- Added API-key role reassignment while preserving key identity, credential material, expiry, creation time, and revocation state. REST and MCP authorization reload the current assignment before each authorization decision.
- Retained the Read-only, AI SQL, Maintenance, and Full templates as copy-on-create initialization helpers.
- Added SQLite v11 side tables for role revisions and RBAC audit records without changing the `roles` table shape. Existing rules and API keys remain compatible; unknown rules are not dropped or widened.

This is an installable review candidate only. It has not been tagged, published as a formal GitHub release, or deployed to production.
