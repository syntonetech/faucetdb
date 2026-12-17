# Isolated upgrade and rollback notes

RC3 is an isolated test candidate and has not been approved for production. Use these steps only in an isolated environment.

## Before upgrade

1. Stop the isolated test instance.
2. Back up its executable, configuration, and complete SQLite data directory while the process is stopped. Record SHA-256 hashes of the backup files.
3. Extract the `.6.6-rc3` package into a separate directory and verify its checksum. Keep the prior test executable and backup intact.

## Upgrade and validate

1. Point the candidate only at the copied test configuration and database.
2. Start it and verify `faucet version --json`, health endpoints, the admin UI, REST and MCP authorization, API-key role changes, and the non-secret audit records.
3. RC3 introduces no SQLite migration. V11's `role_revisions` and `system_rbac_audit` tables remain unchanged, as do existing role, access-rule, and API-key records.
4. Review `server.trusted_proxies` before testing through a proxy. Add only the exact direct peer addresses used by the isolated test chain; do not copy production proxy addresses or secrets into a test configuration.

## Rollback

1. Stop the candidate and close the isolated test entry point.
2. Restore the prior executable and configuration. The optional `server.trusted_proxies` key is ignored by prior versions; V11 tables may remain. If the test changed role assignments or other database records, restore the pre-upgrade SQLite backup as well. Restoring that backup discards all writes made after the backup.
3. Start the prior version against the restored test files and confirm its version and health.

Do not restore a database backup over a running process. This note is not a production change procedure.

