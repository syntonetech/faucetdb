# Faucet `.6.4` → `.6.5` production upgrade and rollback

This is an operator runbook for a Windows x64 installation using IIS HttpPlatformHandler and the reviewed Nginx example. It was prepared without connecting to a production server. No script stops a service automatically. A named administrator must verify all paths, acquire maintenance approval, and perform the procedure during the approved window.

## Fixed candidate and required operator inputs

Use only the `.6.5-rc2` Windows x64 bundle and the exact values in the accompanying `RC2-DEPLOYMENT-MANIFEST.txt` and adjacent `.sha256` sidecars. Before deployment, transcribe and independently verify the candidate Commit, EXE SHA-256 and ZIP SHA-256 in the approved change record. Do not rebuild or substitute another package.

The following values in the examples are placeholders. Resolve them from the production server; do not assume these sample paths match production:

| Script parameter | Operator must fill with |
|---|---|
| `AppRoot` | Complete current `.6.4` program directory, including `faucet.exe`, `Start.bat`, and the IIS application files. |
| `ConfigRoot` | Complete directory containing the actual `faucet.yaml` and any referenced configuration/key files. |
| `ConfigFile` | Exact YAML path passed by `Start.bat`; never print its contents. |
| `DataRoot` | Exact `--data-dir` path. It must contain `faucet.db` and may contain `faucet.db-wal`, `faucet.db-shm`, logs and PID files. |
| `StartBatPath` | Exact batch file launched by HttpPlatformHandler. |
| `WebConfigPath` | Exact site `web.config`. |
| `NginxConfigPath` | Exact included Faucet Nginx configuration. Back up any additional included ACL or site files that the change will edit. |
| `Sqlite3Exe` | A trusted SQLite command-line tool on the server, for read-only `-readonly` inspection. Do not download tools during the maintenance window. |
| `BackupRoot` | New, empty, access-controlled directory on an approved backup volume, outside App/Config/Data. |
| `ForensicRoot` | New directory on an approved volume for the rollback map, staging, and current deployment-file copies. The current App/Config/Data directories are preserved as sibling hold directories on their original volumes. |
| `SiteName` / `AppPoolName` | Exact IIS site and application pool identities. |
| `HealthBaseUrl` | Local or approved internal Faucet base URL, such as `http://127.0.0.1:<port>`. |

`Start.bat`, `web.config`, and `nginx-faucet.conf` contain example absolute paths/domains. The `.6.5` examples use `C:\Faucet\...`, whereas the published `.6.4` sample uses `D:\Faucet\...`; this is a packaging-example path change, not an instruction to move a production installation. Keep the existing production paths unless the approved change specifically migrates them. Do not copy example Nginx domains, certificate paths, upstream hosts or ACL includes into production.

## 1. Package and baseline review

1. Copy the candidate bundle to an approved staging directory without replacing the existing `.6.4` release directory or `.6.5` RC1. Verify the RC2 EXE/ZIP hashes against both sidecars and the release manifest. Verify every package entry in `checksums.txt`; compare `git-commit.txt`, `build-record.json`, the expected Commit and `faucet.exe version --json` on the staged executable.
2. Review both SBOMs, `CHANGELOG.md`, `SECURITY.md`, `WINDOWS-DEPLOYMENT.md`, and this production kit. The Runtime and Build/Dev SBOMs have different scopes; use the counts and advisories in the RC2 build record.
3. Have the production owner and application owner confirm the change window, traffic freeze, rollback decision-maker, IIS site/app pool, Nginx instance, exact paths, ACL/ownership, storage capacity, and a second operator to verify each destructive file replacement.
4. Preserve the current `.6.4` package, EXE hash, `Config`, `Data`, `Start.bat`, `web.config`, Nginx config and any referenced deployment files. Do not reuse the old `.6.5` RC1 as the production candidate.

## 2. Read-only preflight

From an elevated PowerShell prompt, first edit the example invocation with the exact paths. The script reads file metadata, the `.6.4` executable hash, configuration/deployment file text only for path checks, and SQLite metadata via `sqlite3.exe -readonly`. It does not print YAML, DSN, database contents, API key hash/plaintext, or knowledge payload. It does not call a production HTTP endpoint, stop a process, or write to App/Config/Data. It writes one summary JSON only when the operator supplies a new `SnapshotPath`; keep that snapshot in the internal change record.

```powershell
Set-Location '<extracted-candidate>\Production-Upgrade'
.\preflight-readonly.ps1 `
  -AppRoot '<current .6.4 app directory>' `
  -ConfigRoot '<current config directory>' `
  -ConfigFile '<actual faucet.yaml path>' `
  -DataRoot '<actual --data-dir>' `
  -StartBatPath '<actual Start.bat>' `
  -WebConfigPath '<actual web.config>' `
  -NginxConfigPath '<actual Faucet Nginx include>' `
  -Sqlite3Exe '<trusted sqlite3.exe>' `
  -CandidateRoot '<extracted RC2 package>' `
  -ExpectedCommit '<Commit from RC2-DEPLOYMENT-MANIFEST.txt>' `
  -ExpectedExeSha256 '<approved RC2 EXE SHA-256>' `
  -ExpectedZipSha256 '<approved RC2 ZIP SHA-256>' `
  -SnapshotPath '<secure change-record path>\preflight.json'
```

Preflight must complete with all checks passing. Review the `ReadALL/SuposMain` exact GET rule count. If it is 0 or 1, note which rule(s) are missing; do not alter production permissions until the new candidate is active and the authorized administrator is ready to save the role. If a referenced path is missing, the running process cannot be identified, SQLite quick-check is not `ok`, the current EXE does not match `.6.4`, or database/role/key counts cannot be read, stop here.

## 3. Enter maintenance and take a complete backup

1. Announce maintenance and freeze application writes. Pause client traffic at the approved ingress. Do not use permanent deletion during the change. Record the pre-upgrade row-count and status snapshot from preflight.
2. Stop the IIS application pool using the locally approved IIS procedure. The operator, not the script, must stop it. Confirm the Faucet process has exited; do not copy SQLite while it is open. The script fails closed if a Faucet process under `AppRoot` remains.
3. Create a new backup directory on the approved backup volume and run:

```powershell
.\backup-full.ps1 `
  -AppRoot '<current .6.4 app directory>' `
  -ConfigRoot '<current config directory>' `
  -DataRoot '<actual --data-dir>' `
  -StartBatPath '<actual Start.bat>' `
  -WebConfigPath '<actual web.config>' `
  -NginxConfigPath '<actual Faucet Nginx include>' `
  -BackupRoot '<new empty protected backup directory>' `
  -AdditionalDeploymentFiles @('<Nginx main/ACL/IIS file only if this change will modify it>') `
  -ConfirmServiceStopped
```

`-AdditionalDeploymentFiles` is optional. Include every other IIS/Nginx/ACL/certificate file that the approved change will modify; omit it when no additional deployment file changes. The script copies the full program, Config, Data (including SQLite WAL/SHM if present), and named deployment files; records source DACLs in `acl-manifest.json`; writes a source-path map and SHA-256 manifest; applies a restrictive ACL to the backup root; and verifies every copied file. Rollback restores saved DACLs for App/Config/Data and deployment targets; owner/group identity remains the server's current identity and must be reviewed if the server account changed. The script never deletes the source. Keep a second copy of the manifest in the approved change record or separate protected volume. If copy, ACL, space, or verification fails, leave the incomplete backup untouched, do not deploy, and investigate.

4. Have a second operator verify the complete backup file count and hashes. Confirm the backup contains the `.6.4` executable, actual `faucet.yaml`, entire `Data` directory and every deployment file that may change. Do not proceed on a partial backup.

## 4. Upgrade and migration

1. With the app pool still stopped, extract the fixed RC2 package to a new versioned program directory. Do not overwrite RC1 or the `.6.4` package. Keep the actual production Config and Data locations unchanged.
2. Compare the new deployment files with the current production files. The package examples are not production configuration. Preserve actual `Start.bat`, `web.config`, host/port/config/data paths, TLS, Nginx domain/certificates, and management ACL. Replace only files explicitly reviewed and approved in the change record. Do not overwrite `faucet.yaml` with `faucet.yaml.example`.
3. Use the approved IIS/HPH switch procedure to point the site at the new program path, or copy the reviewed `.6.5` executable into the configured application directory. Keep the `.6.4` backup and old program tree intact.
4. Start the app pool during the maintenance window. Startup runs additive migration v10, adding `system_deletion_audit` and `idx_system_deletion_audit_created`; no existing table or column is changed. The old v6 connection-timeout backfill is guarded to run only if that column is first created; normal `.6.4` databases retain their current timeout values. Monitor the startup log and do not restart repeatedly if migration reports an error.
5. If the process fails to start, SQLite reports an error, the new audit table is absent, or integrity validation fails, stop the candidate and follow the rollback section. Do not run `.6.4` against the migrated live database as a substitute for restoring the complete backup.

## 5. Add only the two `ReadALL` permissions and verify

Use the authenticated administrator UI, not direct SQL. In **Roles**, edit the existing `ReadALL` role. Preserve its other permissions and add only missing rules:

| Service | Component | Method |
|---|---|---|
| `SuposMain` | `_knowledge` | GET |
| `SuposMain` | `_knowledge/*` | GET |

Do not use service `*`, component `*`, or write methods. If either exact rule already exists, do not add a duplicate. Save once and verify the saved role still has its prior `_table` and `_schema` rules. The read-only template change applies only to newly generated templates; saved production roles are not automatically updated. AI SQL and Maintenance templates and backend RBAC checks are unchanged.

Run `verify-upgrade.ps1` with the preflight snapshot, the exact approved Commit and artifact hashes, actual paths, and local health URL. It checks the `.6.5-rc2` process identity, health endpoints, SQLite integrity and v10 table, unchanged services/roles/keys/knowledge summaries, unchanged expiry/revocation and unrelated permission fingerprints, and the two exact service-scoped GET rules. It does not read key material or test authenticated MCP calls.

```powershell
.\verify-upgrade.ps1 `
  -AppRoot '<current .6.5 app directory containing faucet.exe>' `
  -DataRoot '<actual --data-dir>' `
  -Sqlite3Exe '<trusted sqlite3.exe>' `
  -CandidateRoot '<extracted RC2 release directory>' `
  -CandidateZipPath '<RC2 ZIP path>' `
  -BaselineSnapshot '<secure change-record path>\preflight.json' `
  -ExpectedCommit '<Commit from RC2-DEPLOYMENT-MANIFEST.txt>' `
  -ExpectedExeSha256 '<approved RC2 EXE SHA-256>' `
  -ExpectedZipSha256 '<approved RC2 ZIP SHA-256>' `
  -HealthBaseUrl 'http://127.0.0.1:<port>'
```

Separately, using the secret manager and an existing designated read-only API key, have the application owner perform an approved read-only MCP knowledge search against a known non-sensitive item on `SuposMain`. Confirm an unrelated data source remains denied and a knowledge write/admin endpoint remains inaccessible to that API key. Do not paste keys into this runbook, command history or evidence. MCP object results also require the corresponding `_schema` GET permission.

Backend deletion limits remain enforced regardless of UI: an API key must be revoked (`is_active=0`) before permanent deletion; expiry alone is insufficient. A role must be inactive and have no API key rows at all before permanent deletion. No key is cascaded from role deletion, checks/audit are transactional, and audit records contain no key hash or plaintext. During the upgrade window, avoid permanent deletions so the rollback snapshot remains authoritative.

## 6. Acceptance checklist

- [ ] Running executable reports the approved version, Commit, Windows, and amd64; its SHA-256 matches the release manifest.
- [ ] `/healthz` and `/readyz` both return success locally; IIS/HPH starts the intended executable with the original Data and Config paths.
- [ ] `PRAGMA quick_check` returns `ok`; v10 audit table/index exist.
- [ ] Services, role identities/states, key identities/role bindings/active-revoked and expiry summary, and knowledge A–E/review/state summary match preflight. The app does not show A–E as primary names, but API/export kinds remain A–E.
- [ ] `ReadALL` has exactly one GET-only `_knowledge` and one GET-only `_knowledge/*` rule for `SuposMain`; no rule was added for another service and no knowledge write was granted.
- [ ] Existing API key access remains unchanged; test only approved, read-only requests. MCP returns only knowledge and schema objects allowed by this role.
- [ ] IIS/Nginx config tests and local site checks pass. The management routes remain behind their existing ACL; external listener, TLS, certificate, proxy, and firewall paths are unchanged unless specifically approved.
- [ ] Operations owner records logs, verification result, final hashes, approver, and decision to reopen traffic.

Keep traffic frozen if any check fails. Do not “repair” a mismatch by editing SQLite directly.

## 7. Full rollback to `.6.4`

Rollback restores `.6.4` **program, Config, complete Data, and related deployment files** from the same verified backup. It does not attempt a reverse SQLite migration. Data written after backup will be removed from the service state by restoration; preserve the post-upgrade copy for controlled reconciliation.

1. Close the Nginx/public ingress according to the change plan. Stop the IIS application pool manually and confirm the Faucet process has exited. Do not let the script stop it.
2. Choose a new, empty `ForensicRoot`; ensure each App/Config/Data volume has free space for a staged copy of its `.6.4` backup. Run `rollback-full.ps1` with exact source paths, backup path, forensic path, and `-ConfirmServiceStopped -ConfirmMaintenanceWindow -ConfirmRestorePreUpgradeData`. The script verifies the backup manifest, preserves current App/Config/Data as sibling hold directories and deployment files under the forensic directory, then restores the complete `.6.4` backup. It does not delete the backup or forensic copy.

```powershell
.\rollback-full.ps1 `
  -BackupRoot '<verified pre-upgrade backup directory>' `
  -ForensicRoot '<new empty forensic directory>' `
  -AppRoot '<original app directory>' `
  -ConfigRoot '<original config directory>' `
  -DataRoot '<original data directory>' `
  -StartBatPath '<original Start.bat path>' `
  -WebConfigPath '<original web.config path>' `
  -NginxConfigPath '<original Faucet Nginx include path>' `
  -ConfirmServiceStopped -ConfirmMaintenanceWindow -ConfirmRestorePreUpgradeData
```

3. Verify restored `.6.4` EXE hash and `version --json`; verify Config and deployment files against backup manifest; run SQLite `quick_check` against restored Data with a read-only SQLite utility. Verify that the restored Data came from before migration (the audit table may be absent) and that role/key/knowledge baseline matches the saved preflight.
4. Start the `.6.4` site only after all restore checks pass. Check health, application logs, protected management access and existing read-only business/API behavior. Reopen client traffic only after the service owner and administrator approve.
5. Preserve the entire post-upgrade forensic Data copy, logs, hashes and failed candidate. Do not open the migrated copy with `.6.4`; do not merge it with restored Data by filesystem copy. Reconcile any accepted post-backup writes through a separate reviewed process.

If the backup manifest fails, any target path differs from the verified map, or restore steps fail, keep ingress closed and escalate to the incident/DBA owner. Never delete the old backup to make space during rollback.

## Script behavior and operator safety

- `preflight-readonly.ps1`: read-only checks; optional snapshot output goes only to a new operator-specified report path.
- `backup-full.ps1`: copies; requires explicit `-ConfirmServiceStopped`; does not stop processes or alter source files.
- `verify-upgrade.ps1`: read-only filesystem, SQLite and local health checks; does not submit credentials or change role rules.
- `rollback-full.ps1`: destructive restore action; requires three explicit acknowledgement switches, verifies hashes and stopped process state, and preserves replaced content under a new forensic path.
- Scripts are Windows PowerShell 5.1 compatible and use only paths passed by the operator. Static-check their contents before the maintenance window; they do not implement `-WhatIf`. No production endpoint or credential was used to prepare this bundle.
