# Faucet v0.1.15-syntone.6.7-rc1

## Business knowledge maintenance

- API Keys with explicit, service-scoped permissions can create, update, preview/apply imports, review/publish, revoke, delete, export, and query scoped audit history through REST and MCP.
- Added permission IDs to role access rows and a dedicated `knowledge.key_namespace` capability. Existing access rules keep their prior database-only meaning; no existing role receives knowledge write access automatically.
- Natural keys remain unique per service. The namespace capability is required before a write may reveal whether a natural key conflicts across the service. Object-level content permissions remain independently enforced.
- Added Knowledge Editor and Knowledge Manager templates, bilingual permission matrix labels, MCP write-tool visibility filtering, actor-aware review/audit records, revision protection, and permission revalidation when import plans are applied.
- Added SQLite v12 as an additive migration for explicit permission IDs, API Key review/audit identity snapshots, and bounded import/review plans.

## Security and compatibility

- Normal API Keys remain non-admin identities and knowledge permissions do not grant database writes or Faucet administration.
- REST and MCP maintenance operations use the same service authorization and transactional store paths.
- Existing knowledge rows, stable IDs, natural keys, revisions, review state, and legacy role rules are preserved by the migration.
- Candidate verification includes actual Windows x64 EXE REST/MCP protocol smoke tests against synthetic SQLite data. No production database or business knowledge is bundled.

This is a review candidate, not a formal release. See `UPGRADE-AND-ROLLBACK.md` before using it with any persistent data.
