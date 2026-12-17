# Windows x64 RC2 candidate and production preparation

This document describes candidate validation and links the production upgrade procedure for `v0.1.15-syntone.6.5-rc2`. The candidate is not formally released. The production runbook is a prepared procedure only; the candidate build did not connect to or change a production server. The package retains the IIS HttpPlatformHandler launch pattern and does not install or reconfigure IIS, HttpPlatformHandler, Nginx, or a Windows service.

For the production change without an isolated environment, use `Production-Upgrade/PRODUCTION-UPGRADE.md`. It requires a full pre-upgrade backup and SHA-256 verification, records the `.6.4` baseline, verifies the additive v10 schema and preserved records, documents the manual SuposMain `ReadALL` permission step, and restores the `.6.4` program, Config, Data, and deployment files on rollback.

## Verify the candidate files

From the downloaded archive directory, compare the EXE and ZIP with their adjacent SHA-256 sidecars and check every listed file against `checksums.txt`. Compare `git-commit.txt` with the output of:

```powershell
& .\faucet.exe version --json
```

Review `build-record.json`, both CycloneDX SBOM files, `CHANGELOG.md`, `SECURITY.md`, and `NOTICE` before running the candidate.

## Optional local smoke with disposable data

Extract the ZIP to an isolated test folder. Use a new empty data directory and bind only to loopback:

```powershell
New-Item -ItemType Directory -Force -Path 'C:\Faucet-RC2\Data' | Out-Null
Set-Location 'C:\Faucet-RC2\App'
& .\faucet.exe --data-dir 'C:\Faucet-RC2\Data' serve --foreground --host 127.0.0.1 --port 8080
```

Open `http://127.0.0.1:8080`, create a disposable administrator account, and add only a test database or disposable local SQLite file. Check `/healthz`, `/readyz`, and the administrator version display.

Before accepting the candidate, verify API Key creation, normal requests, revocation, authentication failure after revocation, and the permanent-delete rules. Active keys—including keys past their expiry time but not revoked—must be rejected for permanent deletion. Role deletion must be rejected while the role is active or any key record still references it. After revoking and permanently deleting all attached keys, an inactive role can be deleted. Check that unrelated keys and roles continue to work and that the audit contains no key hash or plaintext.

Then verify REST and MCP access with the intended test role, and check the English and Chinese management UI. The deployment examples (`Start.bat`, `web.config`, and `nginx-faucet.conf`) are reference files; review them against the specific isolated host before use.

## SQLite migration and rollback

The first startup runs additive SQLite migration v10 after the existing v9 business knowledge schema. Migration v10 creates the permanent-deletion audit table. This optional smoke uses only disposable local data; for the production migration/rollback procedure, use `Production-Upgrade/PRODUCTION-UPGRADE.md`.

For an isolated upgrade compatibility exercise, stop the prior Faucet process cleanly, take a complete copy of its data directory and launch configuration, and use a disposable copy of that backup. Do not test a migration against the only copy of existing data.

To roll back, stop Faucet and follow `Production-Upgrade/PRODUCTION-UPGRADE.md` to restore the complete `.6.4` App, Config, Data, Start.bat, `web.config`, Nginx include, and any additional deployment files captured in the backup. Restoring the old executable alone cannot recover records permanently deleted while RC2 was running. Verify the restored `.6.4` executable and SQLite data before reopening client traffic.

## Deployment assumptions and limits

- This archive targets Windows x64 only.
- HTTPS termination, authentication, IIS/HttpPlatformHandler process behavior, reverse-proxy limits, NTFS ACLs and firewall rules must be tested in the intended isolated deployment topology.
- The included SQLite config store contains administrators, API key hashes, role rules, service configuration and business knowledge; protect the complete data directory and backups.
- Do not copy real production credentials or business data into a local smoke environment.
