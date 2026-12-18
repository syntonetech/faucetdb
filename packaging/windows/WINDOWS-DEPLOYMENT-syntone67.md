# Faucet v0.1.15-syntone.6.7-rc1 Windows x64 candidate

This candidate is for isolated validation only. Do not point it at production configuration, credentials, or data.

## Verify and start

1. Verify the EXE and ZIP against their adjacent SHA-256 sidecars. After extraction, verify every path listed by `checksums.txt`.
2. Extract to a new, isolated directory. Copy `faucet.yaml.example`, set a separate test data directory, and use synthetic credentials.
3. Start `faucet.exe` with the copied configuration and data directory. Verify `faucet.exe version --json` reports `v0.1.15-syntone.6.7-rc1`, `windows`, and `amd64`.
4. Confirm `/healthz`, the embedded UI routes, and the REST/MCP endpoints. Use an isolated SQLite service for maintenance tests.
5. Create synthetic Read-only, Knowledge Editor, Knowledge Manager, and object-scoped roles. Verify read, import preview/apply, review, revoke, export, audit, permission revocation, API Key role changes, and cross-service/object denial. Verify an object-scoped role without `knowledge.key_namespace` receives the same denial for existing and missing natural keys.
6. Review `CHANGELOG.md`, both SBOMs, and `build-record.json`. The runtime SBOM excludes development-only UI/build dependencies; the build/development SBOM records the full source dependency scan.

## SQLite v12

The v12 migration is additive. It adds explicit `permission_id` storage to role access rows, API Key reviewer/audit identity snapshots, and a plan table for bounded import/review plans. Existing role rules receive an empty permission ID and keep their prior database authorization meaning; they do not gain knowledge permissions. Existing knowledge IDs, payloads, natural keys, revisions, review state, and audit rows are preserved.

## Scope

The candidate package does not install a Windows service or change IIS, HttpPlatformHandler, Nginx, firewall, or system configuration. Perform upgrade/rollback rehearsal only against a complete copy of the intended data and configuration. See `UPGRADE-AND-ROLLBACK.md`.
