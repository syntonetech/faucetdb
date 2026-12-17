package config

import (
	"context"
	"path/filepath"
	"testing"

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
