package config

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/faucetdb/faucet/internal/model"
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
