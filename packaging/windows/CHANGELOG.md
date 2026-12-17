# v0.1.15-syntone.6.5-rc2 (production candidate; not a formal release)

## Production preparation and ReadALL scope

- Rebuilds Windows x64 from the reviewed `.6.5` line with the read-only template's two service-scoped GET rules for `_knowledge` and `_knowledge/*`.
- Keeps these knowledge grants GET-only and limited to the services selected for the read-only template. AI SQL, Maintenance, other templates, MCP authorization, and administrator-only knowledge management are unchanged.
- Existing saved roles are not rewritten by the SQLite migration. For production `ReadALL`, an administrator must add the two GET rules for `SuposMain` separately and preserve its other rules.
- Adds a read-only preflight, complete backup with SHA-256 manifest, post-upgrade verification, and full `.6.4` rollback kit. Scripts require explicit site paths and do not stop services.
- Runs the legacy v6 connection-timeout default backfill only when `connect_timeout_ms` is first added. Reopening an existing `.6.4` database no longer resets an intentionally configured zero timeout.

## Compatibility

- SQLite v10 adds only `system_deletion_audit` and its timestamp index. Existing tables, columns, knowledge records, roles, API keys, permission rules, key expiry, and revocation state are not rewritten.
- This package remains a candidate. It has not been tagged, published, or deployed to production.

---

# v0.1.15-syntone.6.5-rc1 (candidate; not a formal release)

## Added and improved

- Synchronized with upstream `main` at commit `6c374ae6c77bc6b21a3493933497b49d86909110`, retaining SyntoneTech security, RBAC, resource governance, business knowledge, and configuration behavior while incorporating upstream data-source pause/resume/reconnect lifecycle fixes.
- Added administrator-only permanent deletion for revoked API keys and for inactive roles with no API key records. Deletion checks run in SQLite transactions, permission rules are cleaned up by their existing foreign-key policy, and a non-secret audit record is written atomically.
- Added SQLite v10 audit storage after the existing v9 business knowledge migration. The audit contains the administrator ID, resource ID/name and (for an API key) its short prefix; it never stores the key hash or plaintext.
- Added GET-only `_knowledge` and `_knowledge/*` rules to the read-only role template. AI SQL and maintenance templates, existing saved roles, and administrator-only knowledge management remain unchanged.
- Replaced A–E as primary business knowledge names in the management UI with bilingual category names and meaningful query-knowledge subtypes. Imported/exported codes and API/schema contracts remain unchanged.
- Expanded Chinese/English coverage across MCP tool and argument descriptions, configuration guidance, connection validation, API explorer states, role/key deletion flows and other visible UI text. Added automated checks for locale parity, interpolation parity, literal translation references and dynamic MCP/status translation maps.
- Rewrote English and Simplified Chinese project READMEs and removed fork-side npm, Docker Hub and Homebrew publisher automation. The fork keeps the compatible upstream module path, `faucet` CLI, REST routes and MCP identifiers.

## Compatibility and validation

- Existing REST/MCP protocol names, argument names, request schemas, configuration keys, business knowledge JSON schema and ordinary key revocation endpoint remain compatible.
- SQLite v10 is additive. Back up the full SQLite data directory before starting this candidate; a rollback that needs to recover data deleted during the candidate must restore the pre-upgrade backup along with the prior executable.
- This is a Windows x64 review candidate. It has not been tagged as a formal release or deployed to production. See `WINDOWS-DEPLOYMENT.md` for isolated validation and rollback guidance.

---

# v0.1.15-syntone.6.4

## Third-stage additions

- Added versioned A–E business knowledge management in SQLite v9, including Admin-only maintenance, revision checks, audit history, import preview, exact duplicate candidates, batch review/revocation, object drift handling, and JSON export.
- Added the bilingual embedded knowledge UI and two read-only MCP tools (`faucet_search_knowledge`, `faucet_get_knowledge`); five catalog tools can opt into authorized knowledge context. MCP response budget remains 1 MiB.
- Added the 1.0.0 JSON Schema, full A–E example, external Agent/Admin API handbook, and machine-readable build record to the Windows candidate archive.
- Updated kin-openapi, MySQL Driver, httprate, JWT/v5, x/term, and the independently protocol-tested MCP-Go protocol library. SQL Server Driver, Snowflake Driver, npm batch updates, and upstream changes remain out of this candidate.

## Added and improved

- Added per-data-source connection pool and query timeout settings to the admin UI and API, with recommended defaults, validation, partial update semantics and explicit reset.
- Applied pool changes to the active `database/sql` pool. Connector replacement is prepared and verified before persistence; in-flight requests finish on a leased old pool before it closes.
- Added bounded query contexts for MCP tools/resources and REST data/schema/procedure/contract operations. The existing Raw SQL timeout argument remains supported and is clamped to the data-source maximum.
- Added SQLite migrations for per-data-source connect/query timeouts and a marker that preserves legacy pool-zero behavior until an administrator explicitly edits or resets pool settings.
- Added administrator editing for API key display names and descriptions. The update path changes only the name/description; key material, ID, role permissions, expiry and active/revoked state remain unchanged.
- Added editable business descriptions for data sources, roles and API keys, including Chinese text, list display and explicit clearing of an existing description.
- Added SQLite v8 description columns for services and API keys; existing rows receive empty descriptions.

## Compatibility and upgrade

- New data sources default to pool 10/2, 300-second maximum lifetime, 60-second idle time, 30-second default query timeout and 120-second maximum query timeout. Configurable connection timeout is shown for SQL Server, PostgreSQL and MySQL; unsupported drivers do not expose a false setting.
- Existing pool columns are not rewritten. Existing Raw SQL maximum timeout migrates from 300 to 120 seconds; default remains 30 seconds. Review services that rely on long-running statements.
- No YAML data-source configuration is used by the current runtime flow; no sample YAML change is required. Startup applies additive SQLite migrations automatically.
- Upgrade can replace `faucet.exe` only if existing launch arguments and data/config paths stay the same. Back up the complete SQLite `Data` directory before startup migration. Rollback to .6.3 requires restoring that pre-upgrade Data backup because .6.3 cannot scan the new `services` and `api_keys` columns.
- No production deployment or live database/permission change is part of this candidate.

## Validation limits

- Full Go tests, race tests and vet passed; symbol-level vulnerability scan found no reachable Go advisories. UI production build, i18n/unit tests and 10 Chromium E2E tests passed. Isolated PostgreSQL/Nginx query-cancellation and transaction-reuse evidence is in the phase-three validation report. SQL Server and IIS/HttpPlatformHandler have not been validated; the configured 32 MiB knowledge upload limit still requires a full IIS/HPH/Nginx chain test. No production environment was used.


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
