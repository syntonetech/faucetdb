# .6.6 RC3 to .6.7 RC1 isolated upgrade and rollback

This runbook is for an isolated rehearsal. The candidate is not approved for production deployment. Do not use production credentials, stop production services, or write production data during this candidate review.

## Baseline and candidate identity

The verified local `.6.6 RC3 Final` baseline is commit `05004c7dbde13a9e7475cd530b3b07cd3f3e97c7`; its Windows x64 EXE SHA-256 is `d21454749c478dee2281e0a882f7d90f0c83de8ba787e0b35aefb1d1138272ae`. Confirm the exact baseline installed in the target environment from its own version output and approved deployment record; do not assume the local artifact is the deployed binary. Use the `.6.7 RC1` commit and hashes from this package's manifest and sidecars.

## Before upgrade

1. Stop only the isolated test instance. Confirm its process has exited.
2. Make a complete copy of the executable, configuration, SQLite data directory (including any WAL/SHM files), deployment scripts, and reverse-proxy configuration. Record hashes and keep the backup separate from the candidate directory.
3. Extract `.6.7 RC1` into a new directory. Verify sidecars and all package checksums. Do not overwrite or remove the baseline package or backup.
4. Use only the copied configuration and copied database for the rehearsal.

## Upgrade and validate

1. Start `.6.7 RC1` against the isolated data copy. The application applies the additive SQLite v12 migration on startup. Do not copy a live SQLite database while Faucet is running.
2. Confirm the executable version/commit, health endpoint, UI navigation and refresh, HTTPS/HTTP MCP endpoint display, REST API, and MCP `initialize`, `tools/list`, and `tools/call` behavior.
3. Verify old roles and keys remain present and retain their previous access. Existing rules have an empty `permission_id`; they do not automatically gain knowledge access. Configure new knowledge capabilities explicitly in the isolated role UI.
4. Run the synthetic REST/MCP acceptance scenarios described in `WINDOWS-DEPLOYMENT.md`, including object scope, key namespace conflict permission, review separation, audit scope, import-plan revocation, and revision conflicts.
5. Check SQLite integrity and compare pre/post counts for roles, API keys, knowledge records, review states, and audit history without exporting secrets or business payloads.

## Rollback

1. Stop `.6.7 RC1` and confirm the process has exited.
2. Restore the prior `.6.6 RC3` executable, configuration, deployment files, and the complete pre-upgrade SQLite backup as a set. Do not restore a database backup over a running process.
3. Start the restored baseline against the restored data and verify version and health. Restoring the full backup removes all writes made after that backup.

SQLite v12 is additive, but this candidate's new `permission_id` and knowledge actor columns are not a substitute for restoring the full backup. Replacing only the executable is not a rollback procedure.
