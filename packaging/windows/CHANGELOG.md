# v0.1.15-syntone.6.3

- Added optional verified WinSW service tooling and loopback Nginx guidance for streaming. Existing IIS forwarding behavior is unchanged.
- Fixed parameterized schema resources using the existing schema grants for all pages, bounded responses and audited column reads.
- Scoped SQL Server primary-key discovery to the configured user table and ordered keys by ordinal. No database migration.

# v0.1.15-syntone.6.2

## Fixed and improved

- Canonicalized short and configured-schema-qualified SQL Server/PostgreSQL names before object authorization and connector use; historical short-name RBAC rules remain effective.
- Added bounded object-authorization aggregates and non-sensitive rejection/truncation categories to MCP audit records.
- Exposed version, commit, build time, logical build ID, and process start time through the existing administrator-only system info API.
- Forwarded SSE flushes through HTTP logging, renewed the existing write deadline after each GET flush and canceled listeners on successful same-key DELETE or graceful shutdown.
- Retained mcp-go v1.7.0 protocol negotiation, legacy GET SSE heartbeat, and modern GET/DELETE 405 behavior.

## Compatibility

- No YAML keys or SQLite migrations were added. Existing Start.bat and web.config remain compatible. Schema-qualified calls accept only configured-default-schema schema.table; quoted identifiers, names containing literal dots, and cross-database names remain unsupported.

---

# v0.1.15-syntone.6

## Added and fixed

- PostgreSQL nullable routine return metadata no longer breaks catalog reads. SQL Server and PostgreSQL now expose catalog-backed indexes and richer object and column metadata.
- Decimal/Numeric and BigInt values use exact string JSON representations with native type and precision metadata. Local timestamp values no longer gain a UTC suffix.
- Added bounded schema catalog pages, PostgreSQL/SQL Server schema search, and per-object-authorized batch table descriptions.
- Added MCP response and field byte budgets, binary/large structured-field protection, truncation details, and result summary audit fields.
- Updated `golang.org/x/net` to v0.64.0 to address the Go vulnerability scan finding.

## Compatibility

- REST routes, API Key authentication, the existing eight tool names, `faucet_raw_sql`, and `_sql ALL` permission semantics remain.
- BigInt and Decimal/Numeric JSON values are strings. MCP schema Resource now returns a paged catalog envelope; clients that expected the former full schema must use `faucet_describe_table` or `faucet_describe_tables` for details.
- No YAML key or database configuration change was introduced.

## Validation

Local Go, UI, Playwright, and Windows isolated smoke results are recorded in the `MetadataQueryQuality` delivery reports. Production deployment and field checks remain pending.
# v0.1.15-syntone.5

## Added

- Admin-only temporary database discovery for SQL Server and PostgreSQL. Results are capped, connections have a bounded timeout and are closed; failed discovery retains manual database entry.
- Editable data-source API/service name with route preview and explicit review of service-pattern RBAC changes.
- Transactional rename synchronization for exact role rules and stored schema contracts while preserving service ID, API keys, role IDs and DSN/database settings.
- Bilingual role templates for read-only, AI SQL, structured maintenance and full access over explicitly selected services.

## Security and compatibility

- The database discovery endpoint is within the administrator JWT/role route group; API keys cannot call it. Temporary credentials and DSNs are not returned or logged.
- Wildcard role rules are not rewritten. If their effective service match changes, rename is rejected until the administrator confirms the displayed impact.
- SQL Server/PostgreSQL database discovery does not require sysadmin/superuser and does not add a connector or protocol.
- No dependency versions, YAML keys, SQLite schema, MCP tools/resources, API key authentication, RBAC semantics, Host/Origin protection or IIS startup behavior changed.
- Existing roles are not transformed on open. Applying a template to a role requires explicit confirmation before its rules are replaced.

## Configuration and upgrade

No .4-to-.5 YAML or environment-variable changes. Do not overwrite the actual `faucet.yaml` or SQLite data during upgrade. Back up the complete Data directory, actual YAML, `Start.bat`, `web.config`, and relevant Nginx configuration before deployment. Follow `WINDOWS-DEPLOYMENT.md`.

## Validation limits

Automated tests and local Windows EXE MCP smoke are recorded in the candidate verification report. Real SQL Server/PostgreSQL, IIS/Nginx/TLS/firewall, and Codex client acceptance remain required before public production exposure.