package config

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"

	"github.com/faucetdb/faucet/internal/model"
)

// Store manages Faucet's internal configuration state backed by SQLite.
// It persists services, roles, API keys, and admin accounts.
type Store struct {
	db *sqlx.DB
}

// NewStore creates a new config store. Pass empty string for in-memory.
//
// The DSN uses modernc.org/sqlite's "_pragma=name(value)" syntax; the
// go-sqlite3 style "_journal_mode=WAL&_busy_timeout=5000" is silently
// ignored by the pure-Go driver. File-backed stores run in WAL mode with
// synchronous=NORMAL (durable across process crashes, far fewer fsyncs)
// and a 5s busy timeout so RBAC reads are not starved by the occasional
// write. In-memory stores have no journal to configure.
func NewStore(dataDir string) (*Store, error) {
	var dsn string
	if dataDir == "" {
		dsn = ":memory:?_pragma=busy_timeout(5000)"
	} else {
		// The config database holds DSNs, key hashes and the JWT signing
		// secret, so keep the directory and file private to this user.
		if err := os.MkdirAll(dataDir, 0700); err != nil {
			return nil, fmt.Errorf("create data dir: %w", err)
		}
		dsn = filepath.Join(dataDir, "faucet.db") +
			"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	}

	db, err := sqlx.Connect("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open config database: %w", err)
	}

	db.SetMaxOpenConns(1) // SQLite doesn't support concurrent writes

	if dataDir != "" {
		restrictDBFilePerms(filepath.Join(dataDir, "faucet.db"))
	}

	// Enable foreign keys (off by default in SQLite).
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("migrate config database: %w", err)
	}
	return s, nil
}

// Close closes the underlying database connection.
func (s *Store) Close() error {
	return s.db.Close()
}

// ---------------------------------------------------------------------------
// Service CRUD
// ---------------------------------------------------------------------------

// serviceRow is a flat struct that maps 1:1 to the services table columns.
// We use it for sqlx scanning because model.ServiceConfig has a nested Pool
// struct that doesn't map directly to columns.
type serviceRow struct {
	ID                    int64     `db:"id"`
	Name                  string    `db:"name"`
	Label                 string    `db:"label"`
	Description           string    `db:"description"`
	Driver                string    `db:"driver"`
	DSN                   string    `db:"dsn"`
	PrivateKeyPath        string    `db:"private_key_path"`
	SchemaName            string    `db:"schema_name"`
	ReadOnly              bool      `db:"read_only"`
	RawSQLAllowed         bool      `db:"raw_sql_allowed"`
	IsActive              bool      `db:"is_active"`
	SchemaLock            string    `db:"schema_lock"`
	MaxOpenConns          int       `db:"max_open_conns"`
	MaxIdleConns          int       `db:"max_idle_conns"`
	ConnMaxLifetimeMs     int64     `db:"conn_max_lifetime_ms"`
	ConnMaxIdleTimeMs     int64     `db:"conn_max_idle_time_ms"`
	ConnectTimeoutMs      int64     `db:"connect_timeout_ms"`
	DefaultQueryTimeoutMs int64     `db:"default_query_timeout_ms"`
	MaxQueryTimeoutMs     int64     `db:"max_query_timeout_ms"`
	PoolConfigVersion     int       `db:"pool_config_version"`
	CreatedAt             time.Time `db:"created_at"`
	UpdatedAt             time.Time `db:"updated_at"`
}

func serviceRowFromModel(svc *model.ServiceConfig) serviceRow {
	schemaLock := svc.SchemaLock
	if schemaLock == "" {
		schemaLock = "none"
	}
	return serviceRow{
		ID:                    svc.ID,
		Name:                  svc.Name,
		Label:                 svc.Label,
		Description:           svc.Description,
		Driver:                svc.Driver,
		DSN:                   svc.DSN,
		PrivateKeyPath:        svc.PrivateKeyPath,
		SchemaName:            svc.Schema,
		ReadOnly:              svc.ReadOnly,
		RawSQLAllowed:         svc.RawSQL,
		IsActive:              svc.IsActive,
		SchemaLock:            schemaLock,
		MaxOpenConns:          svc.Pool.MaxOpenConns,
		MaxIdleConns:          svc.Pool.MaxIdleConns,
		ConnMaxLifetimeMs:     svc.Pool.ConnMaxLifetime.Milliseconds(),
		ConnMaxIdleTimeMs:     svc.Pool.ConnMaxIdleTime.Milliseconds(),
		ConnectTimeoutMs:      svc.Timeouts.ConnectTimeout.Milliseconds(),
		DefaultQueryTimeoutMs: svc.Timeouts.DefaultQueryTimeout.Milliseconds(),
		MaxQueryTimeoutMs:     svc.Timeouts.MaxQueryTimeout.Milliseconds(),
		PoolConfigVersion:     svc.PoolConfigVersion,
		CreatedAt:             svc.CreatedAt,
		UpdatedAt:             svc.UpdatedAt,
	}
}

func (r serviceRow) toModel() model.ServiceConfig {
	return model.ServiceConfig{
		ID:             r.ID,
		Name:           r.Name,
		Label:          r.Label,
		Description:    r.Description,
		Driver:         r.Driver,
		DSN:            r.DSN,
		PrivateKeyPath: r.PrivateKeyPath,
		Schema:         r.SchemaName,
		ReadOnly:       r.ReadOnly,
		RawSQL:         r.RawSQLAllowed,
		IsActive:       r.IsActive,
		SchemaLock:     r.SchemaLock,
		Pool: model.PoolConfig{
			MaxOpenConns:    r.MaxOpenConns,
			MaxIdleConns:    r.MaxIdleConns,
			ConnMaxLifetime: time.Duration(r.ConnMaxLifetimeMs) * time.Millisecond,
			ConnMaxIdleTime: time.Duration(r.ConnMaxIdleTimeMs) * time.Millisecond,
			PingInterval:    model.DefaultPoolConfig().PingInterval,
		},
		Timeouts: model.TimeoutConfig{
			ConnectTimeout:      time.Duration(r.ConnectTimeoutMs) * time.Millisecond,
			DefaultQueryTimeout: time.Duration(r.DefaultQueryTimeoutMs) * time.Millisecond,
			MaxQueryTimeout:     time.Duration(r.MaxQueryTimeoutMs) * time.Millisecond,
		},
		PoolConfigVersion: r.PoolConfigVersion,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
	}
}

// CreateService inserts a new service configuration. The ID, CreatedAt, and
// UpdatedAt fields on svc are populated after a successful insert.
func (s *Store) CreateService(ctx context.Context, svc *model.ServiceConfig) error {
	now := time.Now().UTC()
	svc.CreatedAt = now
	svc.UpdatedAt = now

	row := serviceRowFromModel(svc)

	const q = `INSERT INTO services
		(name, label, description, driver, dsn, private_key_path, schema_name, read_only, raw_sql_allowed, is_active, schema_lock,
		 max_open_conns, max_idle_conns, conn_max_lifetime_ms, conn_max_idle_time_ms,
		connect_timeout_ms, default_query_timeout_ms, max_query_timeout_ms, pool_config_version,
		 created_at, updated_at)
		VALUES
		(:name, :label, :description, :driver, :dsn, :private_key_path, :schema_name, :read_only, :raw_sql_allowed, :is_active, :schema_lock,
		 :max_open_conns, :max_idle_conns, :conn_max_lifetime_ms, :conn_max_idle_time_ms,
		:connect_timeout_ms, :default_query_timeout_ms, :max_query_timeout_ms, :pool_config_version,
		 :created_at, :updated_at)`

	result, err := s.db.NamedExecContext(ctx, q, row)
	if err != nil {
		return fmt.Errorf("insert service: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get service id: %w", err)
	}
	svc.ID = id
	return nil
}

// GetService returns a service by ID.
func (s *Store) GetService(ctx context.Context, id int64) (*model.ServiceConfig, error) {
	var row serviceRow
	if err := s.db.GetContext(ctx, &row, "SELECT * FROM services WHERE id = ?", id); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get service: %w", err)
	}
	svc := row.toModel()
	return &svc, nil
}

// GetServiceByName returns a service by its unique name.
func (s *Store) GetServiceByName(ctx context.Context, name string) (*model.ServiceConfig, error) {
	var row serviceRow
	if err := s.db.GetContext(ctx, &row, "SELECT * FROM services WHERE name = ?", name); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get service by name: %w", err)
	}
	svc := row.toModel()
	return &svc, nil
}

// ListServices returns all configured service definitions.
func (s *Store) ListServices(ctx context.Context) ([]model.ServiceConfig, error) {
	var rows []serviceRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT * FROM services ORDER BY name"); err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	services := make([]model.ServiceConfig, len(rows))
	for i, r := range rows {
		services[i] = r.toModel()
	}
	return services, nil
}

// UpdateService updates an existing service configuration. The UpdatedAt field
// on svc is refreshed automatically.
func (s *Store) UpdateService(ctx context.Context, svc *model.ServiceConfig) error {
	svc.UpdatedAt = time.Now().UTC()
	row := serviceRowFromModel(svc)

	const q = `UPDATE services SET
		name = :name, label = :label, description = :description, driver = :driver, dsn = :dsn, private_key_path = :private_key_path,
		schema_name = :schema_name, read_only = :read_only, raw_sql_allowed = :raw_sql_allowed,
		is_active = :is_active, schema_lock = :schema_lock, max_open_conns = :max_open_conns,
		max_idle_conns = :max_idle_conns, conn_max_lifetime_ms = :conn_max_lifetime_ms,
		conn_max_idle_time_ms = :conn_max_idle_time_ms,
		connect_timeout_ms = :connect_timeout_ms, default_query_timeout_ms = :default_query_timeout_ms,
		max_query_timeout_ms = :max_query_timeout_ms, pool_config_version = :pool_config_version, updated_at = :updated_at
		WHERE id = :id`

	result, err := s.db.NamedExecContext(ctx, q, row)
	if err != nil {
		return fmt.Errorf("update service: %w", err)
	}

	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update service rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateServiceAndRename atomically saves a service edit together with the
// name-keyed authorization and schema-contract updates.
func (s *Store) UpdateServiceAndRename(ctx context.Context, svc *model.ServiceConfig, oldName string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin service rename: %w", err)
	}
	defer tx.Rollback()
	svc.UpdatedAt = time.Now().UTC()
	row := serviceRowFromModel(svc)
	const q = `UPDATE services SET
		name = :name, label = :label, description = :description, driver = :driver, dsn = :dsn, private_key_path = :private_key_path,
		schema_name = :schema_name, read_only = :read_only, raw_sql_allowed = :raw_sql_allowed,
		is_active = :is_active, schema_lock = :schema_lock, max_open_conns = :max_open_conns,
		max_idle_conns = :max_idle_conns, conn_max_lifetime_ms = :conn_max_lifetime_ms,
		conn_max_idle_time_ms = :conn_max_idle_time_ms,
		connect_timeout_ms = :connect_timeout_ms, default_query_timeout_ms = :default_query_timeout_ms,
		max_query_timeout_ms = :max_query_timeout_ms, pool_config_version = :pool_config_version, updated_at = :updated_at
		WHERE id = :id AND name = :old_name`
	rowWithOldName := struct {
		serviceRow
		OldName string `db:"old_name"`
	}{serviceRow: row, OldName: oldName}
	result, err := tx.NamedExecContext(ctx, q, rowWithOldName)
	if err != nil {
		return fmt.Errorf("update renamed service: %w", err)
	}
	if n, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("check renamed service: %w", err)
	} else if n != 1 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "UPDATE role_access SET service_name = ? WHERE service_name = ?", svc.Name, oldName); err != nil {
		return fmt.Errorf("rename service role rules: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE schema_contracts SET service_name = ? WHERE service_name = ?", svc.Name, oldName); err != nil {
		return fmt.Errorf("rename service schema contracts: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit service rename: %w", err)
	}
	return nil
}

// ServiceNameExists reports whether another service already uses name,
// comparing case-insensitively to match the admin UI's collision rules.
func (s *Store) ServiceNameExists(ctx context.Context, name string, exceptID int64) (bool, error) {
	var exists int
	err := s.db.GetContext(ctx, &exists, "SELECT EXISTS(SELECT 1 FROM services WHERE name = ? COLLATE NOCASE AND id <> ?)", name, exceptID)
	return exists != 0, err
}

// DeleteService removes a service configuration by ID.
func (s *Store) DeleteService(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM services WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete service rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Role CRUD
// ---------------------------------------------------------------------------

// CreateRole inserts a new role. The ID, CreatedAt, and UpdatedAt fields are
// populated after a successful insert.
func (s *Store) CreateRole(ctx context.Context, role *model.Role) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin role creation: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	role.CreatedAt = now
	role.UpdatedAt = now
	role.Revision = 1

	const q = `INSERT INTO roles (name, description, is_active, created_at, updated_at)
		VALUES (:name, :description, :is_active, :created_at, :updated_at)`

	result, err := tx.NamedExecContext(ctx, q, role)
	if err != nil {
		return fmt.Errorf("insert role: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get role id: %w", err)
	}
	role.ID = id
	if _, err := tx.ExecContext(ctx, "INSERT INTO role_revisions (role_id, revision) VALUES (?, 1)", id); err != nil {
		return fmt.Errorf("create role revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role creation: %w", err)
	}
	return nil
}

type roleRevisionReader interface {
	GetContext(context.Context, interface{}, string, ...interface{}) error
}

func readRoleRevision(ctx context.Context, reader roleRevisionReader, roleID int64) (int64, error) {
	var revision int64
	if err := reader.GetContext(ctx, &revision, "SELECT revision FROM role_revisions WHERE role_id = ?", roleID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return revision, nil
}

// GetRole returns a role by ID, including its access rules.
func (s *Store) GetRole(ctx context.Context, id int64) (*model.Role, error) {
	var role model.Role
	if err := s.db.GetContext(ctx, &role, "SELECT * FROM roles WHERE id = ?", id); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get role: %w", err)
	}
	revision, err := readRoleRevision(ctx, s.db, id)
	if err != nil {
		return nil, fmt.Errorf("get role revision: %w", err)
	}
	role.Revision = revision

	access, err := s.GetRoleAccess(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get role access: %w", err)
	}
	role.Access = access
	return &role, nil
}

// GetRoleByName returns a role by its unique name.
func (s *Store) GetRoleByName(ctx context.Context, name string) (*model.Role, error) {
	var role model.Role
	if err := s.db.GetContext(ctx, &role, "SELECT * FROM roles WHERE name = ?", name); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get role by name: %w", err)
	}
	revision, err := readRoleRevision(ctx, s.db, role.ID)
	if err != nil {
		return nil, fmt.Errorf("get role revision: %w", err)
	}
	role.Revision = revision
	access, err := s.GetRoleAccess(ctx, role.ID)
	if err != nil {
		return nil, fmt.Errorf("get role access: %w", err)
	}
	role.Access = access
	return &role, nil
}

// ListRoles returns all configured roles with their access rules.
func (s *Store) ListRoles(ctx context.Context) ([]model.Role, error) {
	var roles []model.Role
	if err := s.db.SelectContext(ctx, &roles, "SELECT * FROM roles ORDER BY name"); err != nil {
		return nil, fmt.Errorf("list roles: %w", err)
	}

	for i := range roles {
		revision, err := readRoleRevision(ctx, s.db, roles[i].ID)
		if err != nil {
			return nil, fmt.Errorf("get role revision for role %d: %w", roles[i].ID, err)
		}
		roles[i].Revision = revision
		access, err := s.GetRoleAccess(ctx, roles[i].ID)
		if err != nil {
			return nil, fmt.Errorf("get role access for role %d: %w", roles[i].ID, err)
		}
		roles[i].Access = access
	}
	return roles, nil
}

// UpdateRole updates an existing role. The UpdatedAt field is refreshed
// automatically.
func (s *Store) UpdateRole(ctx context.Context, role *model.Role) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin role update: %w", err)
	}
	defer tx.Rollback()
	role.UpdatedAt = time.Now().UTC()

	const q = `UPDATE roles SET
		name = :name, description = :description, is_active = :is_active, updated_at = :updated_at
		WHERE id = :id`

	result, err := tx.NamedExecContext(ctx, q, role)
	if err != nil {
		return fmt.Errorf("update role: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update role rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, "UPDATE role_revisions SET revision = revision + 1 WHERE role_id = ?", role.ID); err != nil {
		return fmt.Errorf("increment role revision: %w", err)
	}
	if err := tx.GetContext(ctx, &role.Revision, "SELECT revision FROM role_revisions WHERE role_id = ?", role.ID); err != nil {
		return fmt.Errorf("read updated role revision: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role update: %w", err)
	}
	return nil
}

// CreateRoleWithAccess inserts a role and all of its initial rules atomically.
func (s *Store) CreateRoleWithAccess(ctx context.Context, role *model.Role, actorAdminID int64) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin role creation: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	role.CreatedAt, role.UpdatedAt, role.Revision = now, now, 1
	result, err := tx.NamedExecContext(ctx, `INSERT INTO roles
		(name, description, is_active, created_at, updated_at)
		VALUES (:name, :description, :is_active, :created_at, :updated_at)`, role)
	if err != nil {
		return fmt.Errorf("insert role: %w", err)
	}
	role.ID, err = result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get role id: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO role_revisions (role_id, revision) VALUES (?, 1)", role.ID); err != nil {
		return fmt.Errorf("create role revision: %w", err)
	}
	if err := replaceRoleAccessTx(ctx, tx, role.ID, role.Access); err != nil {
		return err
	}
	access, err := getRoleAccessTx(ctx, tx, role.ID)
	if err != nil {
		return err
	}
	afterJSON, err := json.Marshal(roleAuditSnapshot(*role, access))
	if err != nil {
		return fmt.Errorf("encode new role audit snapshot: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO system_rbac_audit
		(actor_admin_id, action, resource_type, resource_id, resource_label, before_json, after_json)
		VALUES (?, 'role_created', 'role', ?, ?, '{}', ?)`, actorAdminID, role.ID, role.Name, string(afterJSON)); err != nil {
		return fmt.Errorf("audit role creation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role creation: %w", err)
	}
	role.Access = access
	return nil
}

// UpdateRoleConfiguration atomically updates role metadata and, when access
// is non-nil, replaces its rules. expectedRevision protects the saved policy
// from a stale editor. The before/after snapshots and the mutation commit in
// the same SQLite transaction.
func (s *Store) UpdateRoleConfiguration(ctx context.Context, role *model.Role, access []model.RoleAccess, replaceAccess bool, expectedRevision, actorAdminID int64) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin role update: %w", err)
	}
	defer tx.Rollback()

	var before model.Role
	if err := tx.GetContext(ctx, &before, "SELECT * FROM roles WHERE id = ?", role.ID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("read role before update: %w", err)
	}
	before.Revision, err = readRoleRevision(ctx, tx, role.ID)
	if err != nil {
		return fmt.Errorf("read role revision before update: %w", err)
	}
	if before.Revision != expectedRevision {
		return ErrRoleRevisionConflict
	}
	beforeAccess, err := getRoleAccessTx(ctx, tx, role.ID)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	result, err := tx.ExecContext(ctx, `UPDATE roles
		SET name = ?, description = ?, is_active = ?, updated_at = ?
		WHERE id = ?`, role.Name, role.Description, role.IsActive, now, role.ID)
	if err != nil {
		return fmt.Errorf("update role metadata: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update role rows affected: %w", err)
	}
	if changed == 0 {
		return ErrNotFound
	}
	result, err = tx.ExecContext(ctx, `UPDATE role_revisions SET revision = revision + 1
		WHERE role_id = ? AND revision = ?`, role.ID, expectedRevision)
	if err != nil {
		return fmt.Errorf("increment role revision conditionally: %w", err)
	}
	changed, err = result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check role revision update: %w", err)
	}
	if changed == 0 {
		return ErrRoleRevisionConflict
	}
	if replaceAccess {
		if err := replaceRoleAccessTx(ctx, tx, role.ID, access); err != nil {
			return err
		}
	}
	afterAccess := beforeAccess
	if replaceAccess {
		afterAccess, err = getRoleAccessTx(ctx, tx, role.ID)
		if err != nil {
			return err
		}
	}
	beforeJSON, afterJSON := roleAuditSnapshot(before, beforeAccess), roleAuditSnapshot(*role, afterAccess)
	if beforeJSON != afterJSON {
		action := "role_updated"
		if !sameRoleRules(beforeAccess, afterAccess) {
			action = "role_permissions_changed"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO system_rbac_audit
			(actor_admin_id, action, resource_type, resource_id, resource_label, before_json, after_json)
			VALUES (?, ?, 'role', ?, ?, ?, ?)`, actorAdminID, action, role.ID, role.Name, beforeJSON, afterJSON); err != nil {
			return fmt.Errorf("audit role update: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit role update: %w", err)
	}
	role.Access = afterAccess
	role.UpdatedAt = now
	role.Revision = expectedRevision + 1
	return nil
}

func getRoleAccessTx(ctx context.Context, tx *sqlx.Tx, roleID int64) ([]model.RoleAccess, error) {
	var rows []roleAccessRow
	if err := tx.SelectContext(ctx, &rows, "SELECT * FROM role_access WHERE role_id = ? ORDER BY id", roleID); err != nil {
		return nil, fmt.Errorf("get role access in transaction: %w", err)
	}
	access := make([]model.RoleAccess, 0, len(rows))
	for _, row := range rows {
		rule, err := row.toModel()
		if err != nil {
			return nil, err
		}
		access = append(access, rule)
	}
	return access, nil
}

func replaceRoleAccessTx(ctx context.Context, tx *sqlx.Tx, roleID int64, access []model.RoleAccess) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM role_access WHERE role_id = ?", roleID); err != nil {
		return fmt.Errorf("delete existing role access: %w", err)
	}
	const insertQ = `INSERT INTO role_access
		(role_id, service_name, component, verb_mask, permission_id, requestor_mask, filters_json, filter_op)
		VALUES (:role_id, :service_name, :component, :verb_mask, :permission_id, :requestor_mask, :filters_json, :filter_op)`
	for _, rule := range access {
		rule.RoleID = roleID
		if strings.TrimSpace(rule.ServiceName) == "" {
			rule.ServiceName = "*"
		}
		if strings.TrimSpace(rule.Component) == "" {
			rule.Component = "*"
		}
		if rule.FilterOp == "" {
			rule.FilterOp = "AND"
		}
		row, err := roleAccessRowFromModel(rule)
		if err != nil {
			return err
		}
		if _, err := tx.NamedExecContext(ctx, insertQ, row); err != nil {
			return fmt.Errorf("insert role access: %w", err)
		}
	}
	return nil
}

func roleAuditSnapshot(role model.Role, access []model.RoleAccess) string {
	type ruleSnapshot struct {
		ServiceName   string         `json:"service_name"`
		Component     string         `json:"component"`
		VerbMask      int            `json:"verb_mask"`
		PermissionID  string         `json:"permission_id,omitempty"`
		RequestorMask int            `json:"requestor_mask"`
		Filters       []model.Filter `json:"filters"`
		FilterOp      string         `json:"filter_op"`
	}
	rules := make([]ruleSnapshot, 0, len(access))
	for _, rule := range access {
		rules = append(rules, ruleSnapshot{rule.ServiceName, rule.Component, rule.VerbMask, rule.PermissionID, rule.RequestorMask, rule.Filters, rule.FilterOp})
	}
	snapshot := struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		IsActive    bool           `json:"is_active"`
		Access      []ruleSnapshot `json:"access"`
	}{role.Name, role.Description, role.IsActive, rules}
	data, _ := json.Marshal(snapshot)
	return string(data)
}

func sameRoleRules(a, b []model.RoleAccess) bool {
	return roleAuditSnapshot(model.Role{}, a) == roleAuditSnapshot(model.Role{}, b)
}

// PermanentlyDeleteRole conditionally deletes a role and writes its audit row
// in the same transaction. DELETE ... RETURNING is the transaction's first
// statement so SQLite serializes this check with concurrent API-key inserts;
// either the delete wins and a later key insert fails its FK, or the key wins
// and the NOT EXISTS predicate refuses the delete.
func (s *Store) PermanentlyDeleteRole(ctx context.Context, id, actorAdminID int64) error {
	if actorAdminID <= 0 {
		return ErrDeletionActorRequired
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin permanent role deletion: %w", err)
	}
	defer tx.Rollback()

	var name string
	err = tx.QueryRowxContext(ctx, `DELETE FROM roles
		WHERE id = ? AND is_active = 0
		AND NOT EXISTS (SELECT 1 FROM api_keys WHERE role_id = roles.id)
		RETURNING name`, id).Scan(&name)
	if err == sql.ErrNoRows {
		var role struct {
			IsActive bool `db:"is_active"`
		}
		if getErr := tx.GetContext(ctx, &role, "SELECT is_active FROM roles WHERE id = ?", id); getErr != nil {
			if getErr == sql.ErrNoRows {
				return ErrNotFound
			}
			return fmt.Errorf("check role for permanent deletion: %w", getErr)
		}
		if role.IsActive {
			return ErrRoleMustBeInactive
		}
		var keyCount int
		if countErr := tx.GetContext(ctx, &keyCount, "SELECT COUNT(*) FROM api_keys WHERE role_id = ?", id); countErr != nil {
			return fmt.Errorf("count API keys for role: %w", countErr)
		}
		if keyCount > 0 {
			return ErrRoleHasAPIKeys
		}
		// A concurrent role update may have changed the row during the
		// conditional delete. Fail closed rather than retrying implicitly.
		return ErrRoleMustBeInactive
	}
	if err != nil {
		return fmt.Errorf("permanently delete role: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO system_deletion_audit
		(actor_admin_id, action, resource_id, resource_name)
		VALUES (?, 'role_permanently_deleted', ?, ?)`, actorAdminID, id, name); err != nil {
		return fmt.Errorf("audit permanent role deletion: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit permanent role deletion: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// RoleAccess
// ---------------------------------------------------------------------------

// roleAccessRow is a flat struct that maps 1:1 to the role_access table.
// The filters_json column stores the JSON-encoded []model.Filter.
type roleAccessRow struct {
	ID            int64  `db:"id"`
	RoleID        int64  `db:"role_id"`
	ServiceName   string `db:"service_name"`
	Component     string `db:"component"`
	VerbMask      int    `db:"verb_mask"`
	PermissionID  string `db:"permission_id"`
	RequestorMask int    `db:"requestor_mask"`
	FiltersJSON   string `db:"filters_json"`
	FilterOp      string `db:"filter_op"`
}

func roleAccessRowFromModel(a model.RoleAccess) (roleAccessRow, error) {
	filtersJSON, err := json.Marshal(a.Filters)
	if err != nil {
		return roleAccessRow{}, fmt.Errorf("marshal filters: %w", err)
	}
	return roleAccessRow{
		ID:            a.ID,
		RoleID:        a.RoleID,
		ServiceName:   a.ServiceName,
		Component:     a.Component,
		VerbMask:      a.VerbMask,
		PermissionID:  a.PermissionID,
		RequestorMask: a.RequestorMask,
		FiltersJSON:   string(filtersJSON),
		FilterOp:      a.FilterOp,
	}, nil
}

func (r roleAccessRow) toModel() (model.RoleAccess, error) {
	var filters []model.Filter
	if r.FiltersJSON != "" && r.FiltersJSON != "[]" {
		if err := json.Unmarshal([]byte(r.FiltersJSON), &filters); err != nil {
			return model.RoleAccess{}, fmt.Errorf("unmarshal filters: %w", err)
		}
	}
	if filters == nil {
		filters = []model.Filter{}
	}
	return model.RoleAccess{
		ID:            r.ID,
		RoleID:        r.RoleID,
		ServiceName:   r.ServiceName,
		Component:     r.Component,
		VerbMask:      r.VerbMask,
		PermissionID:  r.PermissionID,
		RequestorMask: r.RequestorMask,
		Filters:       filters,
		FilterOp:      r.FilterOp,
	}, nil
}

// SetRoleAccess replaces all access rules for a role within a transaction.
func (s *Store) SetRoleAccess(ctx context.Context, roleID int64, access []model.RoleAccess) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	// Delete existing access rules for this role.
	if _, err := tx.ExecContext(ctx, "DELETE FROM role_access WHERE role_id = ?", roleID); err != nil {
		return fmt.Errorf("delete existing role access: %w", err)
	}

	const insertQ = `INSERT INTO role_access
		(role_id, service_name, component, verb_mask, permission_id, requestor_mask, filters_json, filter_op)
		VALUES (:role_id, :service_name, :component, :verb_mask, :permission_id, :requestor_mask, :filters_json, :filter_op)`

	for _, a := range access {
		a.RoleID = roleID
		// Empty patterns mean "everything"; store them explicitly as "*"
		// so the stored rule reads the way it is enforced.
		if strings.TrimSpace(a.ServiceName) == "" {
			a.ServiceName = "*"
		}
		if strings.TrimSpace(a.Component) == "" {
			a.Component = "*"
		}
		if a.FilterOp == "" {
			a.FilterOp = "AND"
		}
		row, err := roleAccessRowFromModel(a)
		if err != nil {
			return err
		}
		if _, err := tx.NamedExecContext(ctx, insertQ, row); err != nil {
			return fmt.Errorf("insert role access: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE role_revisions SET revision = revision + 1 WHERE role_id = ?", roleID); err != nil {
		return fmt.Errorf("increment role revision after rule replacement: %w", err)
	}

	return tx.Commit()
}

// GetRoleAccess returns all access rules for a role.
func (s *Store) GetRoleAccess(ctx context.Context, roleID int64) ([]model.RoleAccess, error) {
	var rows []roleAccessRow
	if err := s.db.SelectContext(ctx, &rows, "SELECT * FROM role_access WHERE role_id = ? ORDER BY id", roleID); err != nil {
		return nil, fmt.Errorf("get role access: %w", err)
	}

	access := make([]model.RoleAccess, 0, len(rows))
	for _, r := range rows {
		a, err := r.toModel()
		if err != nil {
			return nil, err
		}
		access = append(access, a)
	}
	return access, nil
}

// ---------------------------------------------------------------------------
// Admin CRUD
// ---------------------------------------------------------------------------

// CreateAdmin inserts a new admin account. The ID, CreatedAt, and UpdatedAt
// fields are populated after a successful insert.
func (s *Store) CreateAdmin(ctx context.Context, admin *model.Admin) error {
	now := time.Now().UTC()
	admin.CreatedAt = now
	admin.UpdatedAt = now

	const q = `INSERT INTO admins
		(email, password_hash, name, is_active, is_super_admin, created_at, updated_at)
		VALUES
		(:email, :password_hash, :name, :is_active, :is_super_admin, :created_at, :updated_at)`

	result, err := s.db.NamedExecContext(ctx, q, admin)
	if err != nil {
		return fmt.Errorf("insert admin: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get admin id: %w", err)
	}
	admin.ID = id
	return nil
}

// GetAdminByEmail returns an admin by email address.
func (s *Store) GetAdminByEmail(ctx context.Context, email string) (*model.Admin, error) {
	var admin model.Admin
	if err := s.db.GetContext(ctx, &admin, "SELECT * FROM admins WHERE email = ?", email); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get admin by email: %w", err)
	}
	return &admin, nil
}

// ListAdmins returns all admin accounts.
func (s *Store) ListAdmins(ctx context.Context) ([]model.Admin, error) {
	var admins []model.Admin
	if err := s.db.SelectContext(ctx, &admins, "SELECT * FROM admins ORDER BY email"); err != nil {
		return nil, fmt.Errorf("list admins: %w", err)
	}
	return admins, nil
}

// HasAnyAdmin reports whether at least one admin account exists. This is used
// for first-run detection to trigger the initial setup flow.
func (s *Store) HasAnyAdmin(ctx context.Context) (bool, error) {
	var count int
	if err := s.db.GetContext(ctx, &count, "SELECT COUNT(*) FROM admins"); err != nil {
		return false, fmt.Errorf("count admins: %w", err)
	}
	return count > 0, nil
}

// UpdateAdminLastLogin sets the last_login_at timestamp for an admin.
func (s *Store) UpdateAdminLastLogin(ctx context.Context, id int64) error {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx,
		"UPDATE admins SET last_login_at = ?, updated_at = ? WHERE id = ?", now, now, id)
	if err != nil {
		return fmt.Errorf("update admin last login: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update admin last login rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// API Key management
// ---------------------------------------------------------------------------

// CreateAPIKey inserts a new API key record. The key_hash must already be set
// (use HashAPIKey). The ID and CreatedAt fields are populated after insert.
func (s *Store) CreateAPIKey(ctx context.Context, key *model.APIKey) error {
	key.CreatedAt = time.Now().UTC()

	const q = `INSERT INTO api_keys
		(key_hash, key_prefix, label, description, role_id, is_active, expires_at, created_at)
		VALUES
		(:key_hash, :key_prefix, :label, :description, :role_id, :is_active, :expires_at, :created_at)`

	result, err := s.db.NamedExecContext(ctx, q, key)
	if err != nil {
		return fmt.Errorf("insert api key: %w", err)
	}

	id, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("get api key id: %w", err)
	}
	key.ID = id
	return nil
}

// GetAPIKeyByHash looks up an API key by its SHA-256 hash.
func (s *Store) GetAPIKeyByHash(ctx context.Context, hash string) (*model.APIKey, error) {
	var key model.APIKey
	if err := s.db.GetContext(ctx, &key, "SELECT * FROM api_keys WHERE key_hash = ?", hash); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get api key by hash: %w", err)
	}
	return &key, nil
}

// GetAPIKeyByID returns an API key record for administrator metadata edits.
// The model never serializes KeyHash, so the hash remains private.
func (s *Store) GetAPIKeyByID(ctx context.Context, id int64) (*model.APIKey, error) {
	var key model.APIKey
	if err := s.db.GetContext(ctx, &key, "SELECT * FROM api_keys WHERE id = ?", id); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get api key by id: %w", err)
	}
	return &key, nil
}

// UpdateAPIKeyDetails changes only administrator-facing metadata. Secret,
// role, validity and revocation columns are intentionally untouched.
func (s *Store) UpdateAPIKeyDetails(ctx context.Context, key *model.APIKey) error {
	result, err := s.db.ExecContext(ctx,
		"UPDATE api_keys SET label = ?, description = ? WHERE id = ?",
		key.Label, key.Description, key.ID)
	if err != nil {
		return fmt.Errorf("update api key details: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update api key details rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateAPIKeyAdminFields changes only explicitly supplied display metadata
// and/or the role assignment. Credential material, ID, expiry, creation time
// and active/revoked state are never included in the update statement.
func (s *Store) UpdateAPIKeyAdminFields(ctx context.Context, id int64, label, description *string, newRoleID, expectedRoleID *int64, actorAdminID int64) (*model.APIKey, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin API key update: %w", err)
	}
	defer tx.Rollback()

	var key model.APIKey
	if err := tx.GetContext(ctx, &key, "SELECT * FROM api_keys WHERE id = ?", id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read API key before update: %w", err)
	}
	if newRoleID != nil && expectedRoleID != nil && key.RoleID != *expectedRoleID {
		return nil, ErrAPIKeyRoleConflict
	}
	if newRoleID != nil {
		var targetRoleID int64
		if err := tx.GetContext(ctx, &targetRoleID, "SELECT id FROM roles WHERE id = ?", *newRoleID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("validate target API key role: %w", err)
		}
	}
	oldRoleID := key.RoleID
	if label != nil {
		key.Label = *label
	}
	if description != nil {
		key.Description = *description
	}
	if newRoleID != nil {
		key.RoleID = *newRoleID
	}

	sets := make([]string, 0, 3)
	args := make([]any, 0, 5)
	if label != nil {
		sets = append(sets, "label = ?")
		args = append(args, *label)
	}
	if description != nil {
		sets = append(sets, "description = ?")
		args = append(args, *description)
	}
	if newRoleID != nil {
		sets = append(sets, "role_id = ?")
		args = append(args, *newRoleID)
	}
	if len(sets) > 0 {
		query := "UPDATE api_keys SET " + strings.Join(sets, ", ") + " WHERE id = ?"
		args = append(args, id)
		if newRoleID != nil {
			query += " AND role_id = ?"
			args = append(args, oldRoleID)
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("update API key administrator fields: %w", err)
		}
		n, err := result.RowsAffected()
		if err != nil {
			return nil, fmt.Errorf("update API key rows affected: %w", err)
		}
		if n == 0 {
			if newRoleID != nil {
				return nil, ErrAPIKeyRoleConflict
			}
			return nil, ErrNotFound
		}
	}

	if newRoleID != nil && oldRoleID != *newRoleID {
		before, _ := json.Marshal(map[string]int64{"role_id": oldRoleID})
		after, _ := json.Marshal(map[string]int64{"role_id": *newRoleID})
		if _, err := tx.ExecContext(ctx, `INSERT INTO system_rbac_audit
			(actor_admin_id, action, resource_type, resource_id, resource_label, before_json, after_json)
			VALUES (?, 'api_key_role_changed', 'api_key', ?, ?, ?, ?)`, actorAdminID, id, key.KeyPrefix, string(before), string(after)); err != nil {
			return nil, fmt.Errorf("audit API key role change: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit API key update: %w", err)
	}
	return &key, nil
}

// ListAPIKeys returns all API keys.
func (s *Store) ListAPIKeys(ctx context.Context) ([]model.APIKey, error) {
	var keys []model.APIKey
	if err := s.db.SelectContext(ctx, &keys, "SELECT * FROM api_keys ORDER BY created_at DESC"); err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	return keys, nil
}

// RevokeAPIKey marks an API key as inactive by ID.
func (s *Store) RevokeAPIKey(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx,
		"UPDATE api_keys SET is_active = 0 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("revoke api key: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("revoke api key rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// PermanentlyDeleteAPIKey removes only a revoked API key. It deliberately
// stores no key hash or plaintext in the audit; key_prefix is the same short
// identifier already returned to administrators.
func (s *Store) PermanentlyDeleteAPIKey(ctx context.Context, id, actorAdminID int64) error {
	if actorAdminID <= 0 {
		return ErrDeletionActorRequired
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin permanent API key deletion: %w", err)
	}
	defer tx.Rollback()

	var keyPrefix, label string
	err = tx.QueryRowxContext(ctx, `DELETE FROM api_keys
		WHERE id = ? AND is_active = 0
		RETURNING key_prefix, label`, id).Scan(&keyPrefix, &label)
	if err == sql.ErrNoRows {
		var active bool
		if getErr := tx.GetContext(ctx, &active, "SELECT is_active FROM api_keys WHERE id = ?", id); getErr != nil {
			if getErr == sql.ErrNoRows {
				return ErrNotFound
			}
			return fmt.Errorf("check API key for permanent deletion: %w", getErr)
		}
		if active {
			return ErrAPIKeyMustBeRevoked
		}
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("permanently delete API key: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO system_deletion_audit
		(actor_admin_id, action, resource_id, resource_name, key_prefix)
		VALUES (?, 'api_key_permanently_deleted', ?, ?, ?)`, actorAdminID, id, label, keyPrefix); err != nil {
		return fmt.Errorf("audit permanent API key deletion: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit permanent API key deletion: %w", err)
	}
	return nil
}

// RevokeAPIKeyByPrefix marks an API key as inactive by its prefix.
func (s *Store) RevokeAPIKeyByPrefix(ctx context.Context, prefix string) error {
	result, err := s.db.ExecContext(ctx,
		"UPDATE api_keys SET is_active = 0 WHERE key_prefix = ? AND is_active = 1", prefix)
	if err != nil {
		return fmt.Errorf("revoke api key by prefix: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("revoke api key rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateAPIKeyLastUsed sets the last_used timestamp for an API key.
func (s *Store) UpdateAPIKeyLastUsed(ctx context.Context, id int64) error {
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx,
		"UPDATE api_keys SET last_used = ? WHERE id = ?", now, id)
	if err != nil {
		return fmt.Errorf("update api key last used: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("update api key last used rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// Utility
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Settings (key-value)
// ---------------------------------------------------------------------------

// GetSetting returns the value for a settings key, or ErrNotFound.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.GetContext(ctx, &value, "SELECT value FROM settings WHERE key = ?", key)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("get setting %q: %w", key, err)
	}
	return value, nil
}

// SetSetting upserts a key-value pair in the settings table.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	const q = `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`
	if _, err := s.db.ExecContext(ctx, q, key, value); err != nil {
		return fmt.Errorf("set setting %q: %w", key, err)
	}
	return nil
}

// DeleteSetting removes a setting by key.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM settings WHERE key = ?", key)
	if err != nil {
		return fmt.Errorf("delete setting %q: %w", key, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete setting rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListSettings returns all key-value pairs from the settings table.
func (s *Store) ListSettings(ctx context.Context) (map[string]string, error) {
	type row struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}
	var rows []row
	if err := s.db.SelectContext(ctx, &rows, "SELECT key, value FROM settings ORDER BY key"); err != nil {
		return nil, fmt.Errorf("list settings: %w", err)
	}
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		m[r.Key] = r.Value
	}
	return m, nil
}

// ---------------------------------------------------------------------------
// Utility
// ---------------------------------------------------------------------------

// HashAPIKey returns the hex-encoded SHA-256 hash of a raw API key string.
func HashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// restrictDBFilePerms makes the SQLite file and its WAL sidecars readable
// only by the owner. Errors are ignored: the files may not exist yet and a
// failed chmod must not stop the server.
func restrictDBFilePerms(dbPath string) {
	for _, p := range []string{dbPath, dbPath + "-wal", dbPath + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			_ = os.Chmod(p, 0600)
		}
	}
}
