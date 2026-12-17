# Faucet v0.1.15-syntone.6.6-rc1 Windows x64 candidate

This package is for isolated review and installation testing. It is not formally released. Do not connect it to production systems or production databases as part of this candidate task.

## Verify and install

1. Verify the EXE or ZIP SHA-256 against its adjacent `.sha256` file and `checksums.txt`.
2. Extract to a new isolated test directory. Do not overwrite an existing `.6.5` installation.
3. Copy and review `faucet.yaml.example`; provide a separate test data directory and test credentials.
4. Start the candidate from the isolated directory. Confirm `faucet version --json` reports `v0.1.15-syntone.6.6-rc1`, `windows`, and `amd64`.
5. Use an isolated SQLite database. Confirm the admin interface, one scoped REST read, the same API key through MCP, role reassignment, revocation, and audit records.

## SQLite migration

Startup applies additive SQLite v11 objects after the existing v9 and v10 migrations. V11 creates `role_revisions` and `system_rbac_audit`; it does not add columns to `roles`, rewrite `role_access`, or change API key credentials, expiry, or revocation state. Existing roles start at revision 1. Keep a complete SQLite backup before testing upgrades.

## Scope

The candidate builder only builds, packages, scans, and smoke-checks local artifacts. It does not stop services, change IIS or Nginx, create a Windows service, publish a GitHub release, create a tag, or deploy to production.

