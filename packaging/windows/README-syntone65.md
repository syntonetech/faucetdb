# Faucet v0.1.15-syntone.6.5-rc2 for Windows x64

This is a production-preparation candidate for the SyntoneTech-maintained Faucet fork. It is not a formal `.6.5` release and must not be deployed without administrator approval.

Faucet connects SQL databases to REST endpoints and an MCP server. The admin UI is embedded in `faucet.exe`; the server does not need Node.js. This archive targets the project's existing IIS HttpPlatformHandler launch arrangement. It does not install IIS, Nginx, or a Windows service.

## Package contents

- `faucet.exe`: Windows x64 server with the embedded admin UI.
- `Start.bat`, `web.config`, `nginx-faucet.conf`: deployment examples; review them before use.
- `faucet.yaml.example`: example server configuration. Database connections are managed in the UI/API, not loaded from this YAML sample.
- `README.md`, `README.zh-CN.md`, `WINDOWS-DEPLOYMENT.md`, `CHANGELOG.md`, `SECURITY.md`, `NOTICE`, `LICENSE`.
- `KNOWLEDGE-ADMINISTRATION.md` and the business knowledge JSON Schema/example.
- `Production-Upgrade/`: read-only preflight, complete backup and SHA-256, post-upgrade verification, full rollback scripts, and the production runbook. A site administrator must verify every path before use.
- `sbom-runtime.cdx.json`, `sbom-build-dev.cdx.json`, `build-record.json`, `git-commit.txt`, `checksums.txt`, and `THIRD-PARTY-LICENSES.csv`.
- `THIRD-PARTY-NOTICES.md` and the original runtime dependency license files under `licenses/`.
- Adjacent `.sha256` files for the executable and ZIP archive.

## Candidate changes

- Upstream data-source lifecycle fixes for pause, resume and reconnect, synchronized from the fixed upstream `main` commit listed in `CHANGELOG.md`.
- Administrator-only permanent deletion of revoked API keys. A key that is active, including an expired but not revoked key, must first be revoked. A removed key continues to fail authentication.
- Administrator-only permanent deletion of roles that are inactive and have no API key records. Key records are never deleted as a side effect. Permanent deletion is audited without storing key material.
- Bilingual business knowledge category and subtype names, with the existing A–E codes and API/JSON contracts retained.
- Bilingual MCP tool and parameter descriptions, along with improvements to management page translations.
- The saved `ReadALL` role for `SuposMain` is not changed by upgrade. After upgrade, an administrator must add `_knowledge` GET and `_knowledge/*` GET separately for `SuposMain`; these rules grant no knowledge writes and do not apply to other services.

## Candidate verification and production preparation

1. Verify the downloaded ZIP and executable against their `.sha256` sidecars. Check the entries in `checksums.txt` and confirm `git-commit.txt` matches `faucet.exe version --json`.
2. Review `SECURITY.md`, `WINDOWS-DEPLOYMENT.md`, and `Production-Upgrade/PRODUCTION-UPGRADE.md`. Verify the fixed version, Commit, SHA-256 values, configuration paths, and rollback sources.
3. The production scripts are for an administrator to execute during an approved maintenance window. Candidate preparation itself does not connect to production, deploy, or stop services.

The default admin listener is for local setup. Put an authenticated reverse proxy in front of it before allowing remote access. Restrict filesystem access to the data and configuration directories.

## Compatibility and rollback

Startup applies additive SQLite migration v10 after the existing v9 business knowledge schema. Migration v10 creates the non-secret permanent-deletion audit table. Back up the complete SQLite data directory before opening any existing database with this candidate.

For a rollback, follow `Production-Upgrade/PRODUCTION-UPGRADE.md`: close the entry point and stop Faucet, then restore the `.6.4` program, Config, complete Data directory, and IIS/Nginx/launch files from the pre-upgrade backup. Restoring only the old EXE and leaving upgraded Data is not a complete rollback.

## Source

This is a SyntoneTech-maintained fork of [faucetdb/faucet](https://github.com/faucetdb/faucet). The original MIT license and copyright notices are retained. The compatible Go module path and external CLI, REST, and MCP identifiers remain unchanged.
