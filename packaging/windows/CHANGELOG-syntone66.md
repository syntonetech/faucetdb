# v0.1.15-syntone.6.6-rc1 (Windows x64 candidate; not formally released)

## RBAC and administration

- Added a code-owned, bilingual Permission Catalog that describes current RBAC paths and maps business capabilities to the existing component and verb rules.
- Added a compact, collapsible data-source permission matrix with search, details, exact rule display, and a preserved custom-rule area. Unknown and legacy rules remain visible and continue to apply.
- Added role comparison, copy, key counts, change previews, source and MCP-tool impact summaries, and explicit confirmation for access expansion or reduction.
- Added optimistic role revisions. Role metadata, permission-rule replacement, revision advancement, and non-secret audit snapshots commit together.
- Added API-key role reassignment. The update preserves key identity and credential material, expiry, creation time, and revocation state; current API and MCP authorization reloads the assignment before each authorization decision.
- Added copy-on-create and retained the Read-only, AI SQL, Maintenance, and Full templates as initialization helpers. Templates do not update saved roles.

## Compatibility and migration

- Added SQLite v11 side tables for role revisions and non-secret RBAC audit records. The `roles` table shape is unchanged for older binaries that scan it with `SELECT *`.
- Existing role rules, API keys, hashes, expiry, and revocation status are not rewritten. Unrecognized rules are not discarded or converted to wider permissions.
- API, MCP, CLI, configuration, and business-knowledge identifiers remain unchanged.

## Candidate status

- This is an installable review candidate only. It has not been tagged, published as a formal GitHub release, or deployed to production.
- See `WINDOWS-DEPLOYMENT.md` and `UPGRADE-AND-ROLLBACK.md` before isolated installation tests.

