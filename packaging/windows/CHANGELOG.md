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
