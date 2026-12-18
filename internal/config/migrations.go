package config

import (
	"database/sql"
	"fmt"
	"strings"
)

func (s *Store) migrate() error {
	connectTimeoutColumnExisted, err := s.hasServiceColumn("connect_timeout_ms")
	if err != nil {
		return fmt.Errorf("inspect services migration state: %w", err)
	}
	migrations := []string{
		`CREATE TABLE IF NOT EXISTS services (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT UNIQUE NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			driver TEXT NOT NULL,
			dsn TEXT NOT NULL,
			schema_name TEXT NOT NULL DEFAULT 'public',
			read_only INTEGER NOT NULL DEFAULT 0,
			raw_sql_allowed INTEGER NOT NULL DEFAULT 0,
			is_active INTEGER NOT NULL DEFAULT 1,
			max_open_conns INTEGER NOT NULL DEFAULT 25,
			max_idle_conns INTEGER NOT NULL DEFAULT 5,
			conn_max_lifetime_ms INTEGER NOT NULL DEFAULT 300000,
			conn_max_idle_time_ms INTEGER NOT NULL DEFAULT 60000,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,

		`CREATE TABLE IF NOT EXISTS admins (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			email TEXT UNIQUE NOT NULL,
			password_hash TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			is_active INTEGER NOT NULL DEFAULT 1,
			is_super_admin INTEGER NOT NULL DEFAULT 0,
			last_login_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,

		`CREATE TABLE IF NOT EXISTS roles (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT UNIQUE NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			is_active INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,

		`CREATE TABLE IF NOT EXISTS role_access (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			role_id INTEGER NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
			service_name TEXT NOT NULL DEFAULT '*',
			component TEXT NOT NULL DEFAULT '*',
			verb_mask INTEGER NOT NULL DEFAULT 31,
			requestor_mask INTEGER NOT NULL DEFAULT 1,
			filters_json TEXT NOT NULL DEFAULT '[]',
			filter_op TEXT NOT NULL DEFAULT 'AND'
		)`,

		`CREATE TABLE IF NOT EXISTS api_keys (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key_hash TEXT UNIQUE NOT NULL,
			key_prefix TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			role_id INTEGER NOT NULL REFERENCES roles(id),
			is_active INTEGER NOT NULL DEFAULT 1,
			expires_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			last_used DATETIME
		)`,

		`CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys(key_hash)`,
		`CREATE INDEX IF NOT EXISTS idx_role_access_role_id ON role_access(role_id)`,

		// v2: Add private_key_path for Snowflake JWT / key-pair auth
		`ALTER TABLE services ADD COLUMN private_key_path TEXT NOT NULL DEFAULT ''`,

		// v3: Key-value settings table (telemetry, instance ID, etc.)
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL DEFAULT ''
		)`,

		// v4: Schema contract locking — snapshots of locked table schemas.
		`CREATE TABLE IF NOT EXISTS schema_contracts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			service_name TEXT NOT NULL,
			table_name TEXT NOT NULL,
			schema_json TEXT NOT NULL,
			locked_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			promoted_at DATETIME,
			UNIQUE(service_name, table_name)
		)`,

		// v5: Schema lock mode per service (none, auto, strict).
		`ALTER TABLE services ADD COLUMN schema_lock TEXT NOT NULL DEFAULT 'none'`,

		// v6: Per-service connection and query resource limits. Existing rows
		// receive the documented 10s / 30s / 120s defaults; the Raw SQL cap
		// therefore changes from the historical hard-coded 300s to 120s.
		`ALTER TABLE services ADD COLUMN connect_timeout_ms INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE services ADD COLUMN default_query_timeout_ms INTEGER NOT NULL DEFAULT 30000`,
		`ALTER TABLE services ADD COLUMN max_query_timeout_ms INTEGER NOT NULL DEFAULT 120000`,

		// v7 marks services whose pool zero values use explicit .6.4 semantics.
		// Existing rows retain the behavior of pre-.6.4 connector setup until an
		// administrator edits pool settings or restores recommended defaults.
		`ALTER TABLE services ADD COLUMN pool_config_version INTEGER NOT NULL DEFAULT 0`,

		// v8 adds editable business descriptions to data sources and API keys.
		`ALTER TABLE services ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE api_keys ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
	}

	for _, m := range migrations {
		if _, err := s.db.Exec(m); err != nil {
			// SQLite ALTER TABLE ADD COLUMN fails if column already exists;
			// treat "duplicate column" as a no-op for idempotent migrations.
			if strings.Contains(err.Error(), "duplicate column") {
				continue
			}
			return fmt.Errorf("migration failed: %w\nSQL: %s", err, m)
		}
	}
	// This backfill belongs to the v6 column addition. The migration list is
	// replayed at startup, so only apply it when the column did not exist before
	// this migration run; otherwise a configured zero timeout would be reset on
	// every later .6.4/.6.5 startup.
	if !connectTimeoutColumnExisted {
		if _, err := s.db.Exec(`UPDATE services SET connect_timeout_ms = 10000 WHERE driver IN ('mssql', 'postgres', 'mysql') AND connect_timeout_ms = 0`); err != nil {
			return fmt.Errorf("backfill v6 connection timeouts: %w", err)
		}
	}
	if err := s.migrateKnowledgeV9(); err != nil {
		return err
	}
	if err := s.migrateSystemDeletionAuditV10(); err != nil {
		return err
	}
	if err := s.migrateRBACAuditV11(); err != nil {
		return err
	}
	return s.migrateKnowledgeRBACV12()
}

// migrateKnowledgeRBACV12 adds an explicit permission namespace for knowledge
// operations. Existing role_access rows receive an empty permission_id and
// therefore retain their old database-only meaning.
func (s *Store) migrateKnowledgeRBACV12() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("begin v12 migration: %w", err)
	}
	defer tx.Rollback()
	statements := []string{
		`ALTER TABLE role_access ADD COLUMN permission_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE business_knowledge ADD COLUMN reviewer_type TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE business_knowledge ADD COLUMN reviewer_api_key_id INTEGER`,
		`ALTER TABLE business_knowledge ADD COLUMN reviewer_role_id INTEGER`,
		`ALTER TABLE business_knowledge_audit ADD COLUMN actor_type TEXT NOT NULL DEFAULT 'admin'`,
		`ALTER TABLE business_knowledge_audit ADD COLUMN actor_api_key_id INTEGER`,
		`ALTER TABLE business_knowledge_audit ADD COLUMN actor_role_id INTEGER`,
		`ALTER TABLE business_knowledge_audit ADD COLUMN actor_key_prefix TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE business_knowledge_audit ADD COLUMN actor_role_name TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS business_knowledge_key_plans (
			plan_token TEXT PRIMARY KEY,
			service_id INTEGER NOT NULL REFERENCES services(id) ON DELETE CASCADE,
			actor_api_key_id INTEGER NOT NULL,
			actor_role_id INTEGER NOT NULL,
			plan_type TEXT NOT NULL CHECK(plan_type IN ('import','review')),
			file_sha256 TEXT NOT NULL DEFAULT '',
			plan_json TEXT NOT NULL,
			expires_at DATETIME NOT NULL,
			used_at DATETIME
		)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_key_plans_expiry ON business_knowledge_key_plans(expires_at)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
				continue
			}
			return fmt.Errorf("v12 migration failed: %w\nSQL: %s", err, statement)
		}
	}
	if _, err := tx.Exec(`UPDATE business_knowledge SET reviewer_type='admin' WHERE reviewer_type='' AND reviewer_admin_id IS NOT NULL`); err != nil {
		return fmt.Errorf("v12 migration failed to preserve legacy review actors: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit v12 migration: %w", err)
	}
	return nil
}

// migrateRBACAuditV11 adds optimistic role revisions in a side table so an
// older binary using SELECT * on roles remains compatible, plus durable
// non-secret audit records for role-policy and API-key role changes.
func (s *Store) migrateRBACAuditV11() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("begin v11 migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS role_revisions (
		role_id INTEGER PRIMARY KEY REFERENCES roles(id) ON DELETE CASCADE,
		revision INTEGER NOT NULL DEFAULT 1
	)`); err != nil {
		return fmt.Errorf("v11 migration failed creating role revisions: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO role_revisions (role_id, revision) SELECT id, 1 FROM roles`); err != nil {
		return fmt.Errorf("v11 migration failed backfilling role revisions: %w", err)
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS system_rbac_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor_admin_id INTEGER NOT NULL,
		action TEXT NOT NULL,
		resource_type TEXT NOT NULL,
		resource_id INTEGER NOT NULL,
		resource_label TEXT NOT NULL DEFAULT '',
		before_json TEXT NOT NULL DEFAULT '{}',
		after_json TEXT NOT NULL DEFAULT '{}',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("v11 migration failed: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_system_rbac_audit_created ON system_rbac_audit(created_at, id)`); err != nil {
		return fmt.Errorf("v11 migration failed: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_system_rbac_audit_resource ON system_rbac_audit(resource_type, resource_id, id)`); err != nil {
		return fmt.Errorf("v11 migration failed: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit v11 migration: %w", err)
	}
	return nil
}

func (s *Store) hasServiceColumn(name string) (bool, error) {
	var columns []struct {
		CID        int            `db:"cid"`
		Name       string         `db:"name"`
		Type       string         `db:"type"`
		NotNull    int            `db:"notnull"`
		Default    sql.NullString `db:"dflt_value"`
		PrimaryKey int            `db:"pk"`
	}
	if err := s.db.Select(&columns, "PRAGMA table_info(services)"); err != nil {
		return false, err
	}
	for _, column := range columns {
		if column.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// migrateSystemDeletionAuditV10 adds durable, non-secret audit records for
// administrator-only permanent deletion. It intentionally has no foreign
// keys to roles or API keys so the audit survives the resource deletion.
func (s *Store) migrateSystemDeletionAuditV10() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("begin v10 migration: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS system_deletion_audit (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor_admin_id INTEGER NOT NULL,
		action TEXT NOT NULL CHECK(action IN ('api_key_permanently_deleted','role_permanently_deleted')),
		resource_id INTEGER NOT NULL,
		resource_name TEXT NOT NULL DEFAULT '',
		key_prefix TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("v10 migration failed: %w", err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_system_deletion_audit_created ON system_deletion_audit(created_at, id)`); err != nil {
		return fmt.Errorf("v10 migration failed: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit v10 migration: %w", err)
	}
	return nil
}

// migrateKnowledgeV9 adds business knowledge storage atomically. Keep this as
// one additive migration so a failed DDL statement cannot leave a partial v9.
func (s *Store) migrateKnowledgeV9() error {
	tx, err := s.db.Beginx()
	if err != nil {
		return fmt.Errorf("begin v9 migration: %w", err)
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS business_knowledge (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			service_id INTEGER NOT NULL REFERENCES services(id) ON DELETE CASCADE,
			natural_key TEXT NOT NULL,
			kind TEXT NOT NULL CHECK(kind IN ('A','B','C','D','E')),
			locale TEXT NOT NULL,
			title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			aliases_json TEXT NOT NULL DEFAULT '[]',
			sensitivity TEXT NOT NULL CHECK(sensitivity IN ('public','internal','restricted')),
			source_json TEXT NOT NULL,
			payload_schema_version TEXT NOT NULL CHECK(payload_schema_version = '1.0.0'),
			payload_json TEXT NOT NULL,
			search_text TEXT NOT NULL DEFAULT '',
			review_status TEXT NOT NULL DEFAULT 'needs_review' CHECK(review_status IN ('needs_review','verified','revoked')),
			reviewer_admin_id INTEGER REFERENCES admins(id) ON DELETE SET NULL,
			reviewed_at DATETIME,
			review_note TEXT NOT NULL DEFAULT '',
			state TEXT NOT NULL DEFAULT 'current' CHECK(state IN ('current','stale','retired')),
			exposure TEXT NOT NULL DEFAULT 'available' CHECK(exposure IN ('available','admin_only')),
			valid_from DATETIME,
			valid_to DATETIME,
			schema_fingerprint TEXT NOT NULL DEFAULT '',
			revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
			content_sha256 TEXT NOT NULL,
			duplicate_sha256 TEXT NOT NULL,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(service_id, natural_key, locale)
		)`,
		`CREATE TABLE IF NOT EXISTS business_knowledge_targets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			knowledge_id INTEGER NOT NULL REFERENCES business_knowledge(id) ON DELETE CASCADE,
			ordinal INTEGER NOT NULL,
			schema_name TEXT NOT NULL,
			object_type TEXT NOT NULL CHECK(object_type IN ('table','view','column')),
			object_name TEXT NOT NULL,
			column_name TEXT NOT NULL DEFAULT '',
			target_role TEXT NOT NULL,
			fingerprint TEXT NOT NULL DEFAULT '',
			UNIQUE(knowledge_id, ordinal)
		)`,
		`CREATE TABLE IF NOT EXISTS business_knowledge_audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			service_id INTEGER NOT NULL,
			knowledge_id INTEGER,
			actor_admin_id INTEGER REFERENCES admins(id) ON DELETE SET NULL,
			operation TEXT NOT NULL,
			natural_key TEXT NOT NULL DEFAULT '',
			old_revision INTEGER,
			new_revision INTEGER,
			old_sha256 TEXT NOT NULL DEFAULT '',
			new_sha256 TEXT NOT NULL DEFAULT '',
			details_json TEXT NOT NULL DEFAULT '{}',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS business_knowledge_plans (
			plan_token TEXT PRIMARY KEY,
			service_id INTEGER NOT NULL REFERENCES services(id) ON DELETE CASCADE,
			actor_admin_id INTEGER NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
			plan_type TEXT NOT NULL CHECK(plan_type IN ('import','review')),
			file_sha256 TEXT NOT NULL DEFAULT '',
			plan_json TEXT NOT NULL,
			expires_at DATETIME NOT NULL,
			used_at DATETIME
		)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_service_state ON business_knowledge(service_id, state, review_status, kind, id)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_search ON business_knowledge(service_id, search_text)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_duplicates ON business_knowledge(service_id, duplicate_sha256, id)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_targets_object ON business_knowledge_targets(schema_name, object_name, column_name, knowledge_id)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_audit_service ON business_knowledge_audit(service_id, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_business_knowledge_plans_expiry ON business_knowledge_plans(expires_at)`,
	}
	for _, statement := range statements {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("v9 migration failed: %w\nSQL: %s", err, statement)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit v9 migration: %w", err)
	}
	return nil
}
