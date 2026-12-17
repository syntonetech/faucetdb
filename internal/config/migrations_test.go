package config

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/model"
	"github.com/jmoiron/sqlx"
)

// TestV9ToV10MigrationRecreatesAuditStorage verifies the additive v10 migration
// preserves the pre-existing configuration and v9 business knowledge schema.
func TestV9ToV10MigrationRecreatesAuditStorage(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	role := &model.Role{Name: "migrated-role", IsActive: false}
	if err := store.CreateRole(context.Background(), role); err != nil {
		t.Fatalf("create legacy role: %v", err)
	}
	if _, err := store.db.Exec("DROP TABLE system_deletion_audit"); err != nil {
		t.Fatalf("simulate v9 schema: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close simulated v9 store: %v", err)
	}

	store, err = NewStore(filepath.Clean(dataDir))
	if err != nil {
		t.Fatalf("upgrade v9 store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.GetRole(context.Background(), role.ID); err != nil {
		t.Fatalf("v10 migration did not preserve existing role: %v", err)
	}
	var tableCount int
	if err := store.db.Get(&tableCount, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='business_knowledge'"); err != nil {
		t.Fatalf("check v9 knowledge table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("v9 business_knowledge table count = %d, want 1", tableCount)
	}
	if err := store.db.Get(&tableCount, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='system_deletion_audit'"); err != nil {
		t.Fatalf("check v10 audit table: %v", err)
	}
	if tableCount != 1 {
		t.Fatalf("v10 system_deletion_audit table count = %d, want 1", tableCount)
	}
}

func TestV10ToV11MigrationPreservesRoleRulesAndAPIKeys(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	ctx := context.Background()
	role := &model.Role{Name: "legacy-v10-role", Description: "keep exact policy", IsActive: true}
	if err := store.CreateRole(ctx, role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	access := []model.RoleAccess{
		{ServiceName: "ERP", Component: "_table/订单", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI, FilterOp: "AND"},
		{ServiceName: "ERP", Component: "_knowledge/特殊对象", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI, FilterOp: "AND"},
	}
	if err := store.SetRoleAccess(ctx, role.ID, access); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}
	rawKey := "faucet_legacy_v10_key_00000000001"
	key := &model.APIKey{KeyHash: HashAPIKey(rawKey), KeyPrefix: rawKey[:15], Label: "legacy", RoleID: role.ID, IsActive: false}
	expiry := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Second)
	key.ExpiresAt = &expiry
	if err := store.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if _, err := store.db.Exec("DROP TABLE system_rbac_audit"); err != nil {
		t.Fatalf("simulate v10 audit schema: %v", err)
	}
	if _, err := store.db.Exec("DROP TABLE role_revisions"); err != nil {
		t.Fatalf("simulate v10 role revision schema: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close simulated v10 store: %v", err)
	}

	store, err = NewStore(filepath.Clean(dataDir))
	if err != nil {
		t.Fatalf("upgrade v10 store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	gotRole, err := store.GetRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetRole after migration: %v", err)
	}
	if gotRole.Revision != 1 || gotRole.Name != role.Name || gotRole.Description != role.Description || len(gotRole.Access) != len(access) {
		t.Fatalf("migrated role changed: %+v", gotRole)
	}
	for i, want := range access {
		got := gotRole.Access[i]
		if got.ServiceName != want.ServiceName || got.Component != want.Component || got.VerbMask != want.VerbMask || got.RequestorMask != want.RequestorMask || got.FilterOp != want.FilterOp {
			t.Errorf("migrated rule %d = %+v, want %+v", i, got, want)
		}
	}
	gotKey, err := store.GetAPIKeyByHash(ctx, HashAPIKey(rawKey))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash after migration: %v", err)
	}
	if gotKey.ID != key.ID || gotKey.RoleID != role.ID || gotKey.KeyHash != key.KeyHash || gotKey.IsActive || gotKey.ExpiresAt == nil || !gotKey.ExpiresAt.Equal(expiry) || !gotKey.CreatedAt.Equal(key.CreatedAt) {
		t.Fatalf("migrated API key changed: %+v", gotKey)
	}
	var auditTableCount int
	if err := store.db.Get(&auditTableCount, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='system_rbac_audit'"); err != nil {
		t.Fatalf("check v11 audit table: %v", err)
	}
	if auditTableCount != 1 {
		t.Fatalf("system_rbac_audit table count = %d, want 1", auditTableCount)
	}
	var revisionTableCount int
	if err := store.db.Get(&revisionTableCount, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='role_revisions'"); err != nil {
		t.Fatalf("check v11 role revision table: %v", err)
	}
	if revisionTableCount != 1 {
		t.Fatalf("role_revisions table count = %d, want 1", revisionTableCount)
	}
	var roleRevision int64
	if err := store.db.Get(&roleRevision, "SELECT revision FROM role_revisions WHERE role_id=?", role.ID); err != nil || roleRevision != 1 {
		t.Fatalf("backfilled role revision = %d, err=%v, want 1", roleRevision, err)
	}
	var embeddedRevisionColumnCount int
	if err := store.db.Get(&embeddedRevisionColumnCount, "SELECT COUNT(*) FROM pragma_table_info('roles') WHERE name='revision'"); err != nil {
		t.Fatalf("check roles columns: %v", err)
	}
	if embeddedRevisionColumnCount != 0 {
		t.Fatalf("v11 added %d roles.revision columns; old SELECT * clients require unchanged table shape", embeddedRevisionColumnCount)
	}
}

func TestConnectionTimeoutBackfillDoesNotRewriteExistingValues(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, err := store.db.Exec(`INSERT INTO services (name,driver,dsn,connect_timeout_ms) VALUES ('mssql-zero','mssql','',0)`); err != nil {
		t.Fatalf("insert service: %v", err)
	}
	if err := store.migrate(); err != nil {
		t.Fatalf("re-run migrations: %v", err)
	}
	var timeout int
	if err := store.db.Get(&timeout, `SELECT connect_timeout_ms FROM services WHERE name='mssql-zero'`); err != nil {
		t.Fatalf("read timeout: %v", err)
	}
	if timeout != 0 {
		t.Fatalf("existing zero timeout changed to %d; want 0", timeout)
	}
}

func TestConnectionTimeoutBackfillRunsWhenColumnIsFirstAdded(t *testing.T) {
	dataDir := t.TempDir()
	db, err := sqlx.Connect("sqlite", filepath.Join(dataDir, "faucet.db"))
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	if _, err := db.Exec(`CREATE TABLE services (id INTEGER PRIMARY KEY, name TEXT, driver TEXT, dsn TEXT)`); err != nil {
		t.Fatalf("create legacy services table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO services (name,driver,dsn) VALUES ('mssql-legacy','mssql','')`); err != nil {
		t.Fatalf("insert legacy service: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var timeout int
	if err := store.db.Get(&timeout, `SELECT connect_timeout_ms FROM services WHERE name='mssql-legacy'`); err != nil {
		t.Fatalf("read migrated timeout: %v", err)
	}
	if timeout != 10000 {
		t.Fatalf("first v6 timeout backfill = %d; want 10000", timeout)
	}
}
