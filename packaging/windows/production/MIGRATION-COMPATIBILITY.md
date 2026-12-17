# `.6.4` → `.6.5` SQLite and data compatibility

## Scope and conclusion

Compared the published `.6.4` source at `f572d6569d4fda8699f6211b175862a807893c42` with the `.6.5` candidate source. The existing migrations 1–9 retain their schema definitions. Migration 10 is additive and creates one audit table plus one index in a transaction. There are no `DROP TABLE`, `DROP COLUMN`, column renames, or schema edits to existing tables in the `.6.4` → `.6.5` delta.

| Change | Definition | Compatibility effect |
|---|---|---|
| Added table `system_deletion_audit` | `id INTEGER PRIMARY KEY AUTOINCREMENT`; `actor_admin_id INTEGER NOT NULL`; `action TEXT NOT NULL` limited to `api_key_permanently_deleted` or `role_permanently_deleted`; `resource_id INTEGER NOT NULL`; `resource_name TEXT NOT NULL DEFAULT ''`; `key_prefix TEXT NOT NULL DEFAULT ''`; `created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP` | New audit rows are created only when an administrator permanently deletes an already revoked key or an inactive role with no key references. The table has no foreign key to the deleted resource, so audit rows survive deletion. It does not store an API key hash or plaintext. |
| Added index `idx_system_deletion_audit_created` | `(created_at, id)` | Supports audit ordering; no existing table is changed. |

The candidate also tightens execution of the existing v6 timeout backfill: it now runs only when `connect_timeout_ms` is first added. The old migration list replayed `UPDATE services ... WHERE connect_timeout_ms=0` on every startup, which could reset an intentionally configured zero timeout for SQL Server, PostgreSQL, or MySQL. A normal `.6.4` database already has this column, so `.6.5` preserves its current value. The first upgrade from a schema without this column still receives the historical 10-second defaults.

Migration 10 uses `CREATE TABLE/INDEX IF NOT EXISTS` and commits both statements in a SQLite transaction. Reopening a database is idempotent. The code does not maintain a separate `schema_migrations` ledger; migration identity is represented by the additive DDL and v6 column-presence guard. No destructive SQL is present in the migration.

## Knowledge data and user-facing names

Existing `.6.4` business knowledge is stored by stable A–E `kind` codes under schema v9. `.6.5` does not rewrite those rows, JSON payloads, targets, fingerprints, revisions, review status, reviewer IDs or timestamps. The UI localizes the labels at display time. A record with `kind='A'` through `'E'` therefore keeps the same API/export code and links; only its displayed category/subtype name changes. Import/export schema and REST fields remain the same.

The preflight and acceptance scripts compare counts grouped by `kind`, `review_status`, and `state`; the acceptance script compares the pre/post group data and checks the SQLite integrity result. No knowledge payload or business row is printed by those scripts.

## Roles, API keys and permissions

Migration 10 does not modify `roles`, `role_access`, `api_keys`, or `admins`. Existing role IDs, access rows, role bindings, key IDs, hashes, active/revoked flag, expiry timestamp and last-use metadata are not migrated or reissued. The test procedure compares role identity/state, key ID/role/status/expiry fingerprints, and existing permission-rule content before and after the deployment. It never prints a key hash or raw key.

The read-only template adds exactly these two rules for each service selected by the administrator:

| Service | Component | Verb mask | Meaning |
|---|---|---:|---|
| Selected service | `_knowledge` | `1` | GET only |
| Selected service | `_knowledge/*` | `1` | GET only |

The template's other rules are unchanged. AI SQL and Maintenance receive no knowledge grants. These two rules are restricted to selected service names; do not replace the service with `*`. Existing saved roles are not automatically rewritten by either the app migration or this release candidate. For the production role `ReadALL`, add the two rules for `SuposMain` manually in the Roles UI. Do not grant knowledge POST/PUT/PATCH/DELETE. MCP still checks `_schema` GET for each related object; preserve the role's existing schema rules.

The permanent deletion handlers are administrator-session endpoints. The database layer only deletes an API key whose `is_active=0`; expiry alone does not qualify. Role deletion requires `is_active=0` and no API key rows referencing the role, including revoked or expired keys. Both checks and the non-secret audit insert run transactionally. Role deletion never cascades to API keys. Ordinary API keys do not call the administrative route.

## Production validation limits

This is a source-level migration comparison plus isolated synthetic/packaged validation. It is not a production database inspection. The production scripts require the administrator to record and compare local counts without exporting DSNs, credential values, key material, or business knowledge content. If preflight reports a mismatch, damaged SQLite database, an unexpected schema, or uncertain data path, stop before deployment and resolve the discrepancy first.
