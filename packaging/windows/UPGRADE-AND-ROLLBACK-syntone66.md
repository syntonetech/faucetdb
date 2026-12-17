# Isolated upgrade and rollback notes

This candidate has not been approved for production. Use these steps only in an isolated test environment.

## Before upgrade

1. Stop the isolated test instance.
2. Back up its executable, configuration, and complete SQLite data directory while the process is stopped. Record SHA-256 hashes of the backup files.
3. Extract the `.6.6-rc1` package into a separate directory and verify its checksum. Keep the prior test executable and backup intact.

## Upgrade and validate

1. Point the candidate only at the copied test configuration and database.
2. Start it and verify `faucet version --json`, health endpoints, the admin UI, REST and MCP authorization, API-key role changes, and the non-secret audit records.
3. V11 adds the `role_revisions` and `system_rbac_audit` tables. It leaves the `roles` table shape and existing role, access-rule, and API-key records unchanged.

## Rollback

1. Stop the candidate and close the isolated test entry point.
2. Restore the prior executable and configuration. The additive V11 tables may remain; older code does not need them. If the test changed role assignments or other database records, restore the pre-upgrade SQLite backup as well. Restoring that backup discards all writes made after the backup.
3. Start the prior version against the restored test files and confirm its version and health.

Do not restore a database backup over a running process. This note is not a production change procedure.

