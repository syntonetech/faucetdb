package config

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
)

func TestV11ToV12MigrationPreservesKnowledgeRoleAndAPIKey(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	service := &model.ServiceConfig{Name: "migration-knowledge", Driver: "sqlite", DSN: ":memory:", IsActive: true}
	if err := store.CreateService(ctx, service); err != nil {
		t.Fatal(err)
	}
	admin := &model.Admin{Email: "migration@example.invalid", PasswordHash: "test-hash", Name: "Migration admin", IsActive: true}
	if err := store.CreateAdmin(ctx, admin); err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "legacy-v11", IsActive: true}
	if err := store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	legacyAccess := []model.RoleAccess{{ServiceName: service.Name, Component: "_knowledge/*", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI}}
	if err := store.SetRoleAccess(ctx, role.ID, legacyAccess); err != nil {
		t.Fatal(err)
	}
	rawKey := "faucet_v11_migration_knowledge_key_123"
	apiKey := &model.APIKey{KeyHash: HashAPIKey(rawKey), KeyPrefix: rawKey[:15], Label: "legacy knowledge key", RoleID: role.ID, IsActive: false}
	if err := store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatal(err)
	}
	item := knowledge.ExchangeItem{
		Key: "legacy-knowledge", Kind: "A", Locale: "en-US", Title: "Legacy reviewed knowledge", Targets: []knowledge.Target{},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: knowledge.SchemaVersion,
		Payload: map[string]any{"system_name": "Migration test", "chinese_name": "迁移测试", "purpose": "preservation", "scope": "test only", "naming_rules": []any{}, "query_cautions": []any{}},
	}
	created, err := store.CreateKnowledge(ctx, service.ID, item, nil, admin.ID, true, "approved before v12", "current")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	// Recreate the v11 table shapes while keeping all pre-existing rows intact.
	store, err = NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	legacyColumns := []string{
		`ALTER TABLE role_access DROP COLUMN permission_id`,
		`ALTER TABLE business_knowledge DROP COLUMN reviewer_type`,
		`ALTER TABLE business_knowledge DROP COLUMN reviewer_api_key_id`,
		`ALTER TABLE business_knowledge DROP COLUMN reviewer_role_id`,
		`ALTER TABLE business_knowledge_audit DROP COLUMN actor_type`,
		`ALTER TABLE business_knowledge_audit DROP COLUMN actor_api_key_id`,
		`ALTER TABLE business_knowledge_audit DROP COLUMN actor_role_id`,
		`ALTER TABLE business_knowledge_audit DROP COLUMN actor_key_prefix`,
		`ALTER TABLE business_knowledge_audit DROP COLUMN actor_role_name`,
		`DROP TABLE business_knowledge_key_plans`,
	}
	for _, statement := range legacyColumns {
		if _, err := store.db.Exec(statement); err != nil {
			_ = store.Close()
			t.Fatalf("simulate v11 schema with %q: %v", statement, err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = NewStore(filepath.Clean(dataDir))
	if err != nil {
		t.Fatalf("upgrade v11 config: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	gotRole, err := store.GetRole(ctx, role.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotRole.Access) != 1 || gotRole.Access[0].PermissionID != "" || gotRole.Access[0].Component != legacyAccess[0].Component || gotRole.Access[0].VerbMask != legacyAccess[0].VerbMask {
		t.Fatalf("legacy role rule changed during v12 migration: %+v", gotRole.Access)
	}
	gotKey, err := store.GetAPIKeyByHash(ctx, HashAPIKey(rawKey))
	if err != nil || gotKey.ID != apiKey.ID || gotKey.RoleID != role.ID || gotKey.IsActive {
		t.Fatalf("legacy API key changed during v12 migration: key=%+v err=%v", gotKey, err)
	}
	gotKnowledge, err := store.GetKnowledgeByKey(ctx, service.ID, item.Key, item.Locale)
	if err != nil {
		t.Fatal(err)
	}
	if gotKnowledge.ID != created.ID || gotKnowledge.Revision != created.Revision || gotKnowledge.ReviewStatus != "verified" || gotKnowledge.ReviewerType != "admin" || gotKnowledge.ReviewerAdminID == nil || *gotKnowledge.ReviewerAdminID != admin.ID {
		t.Fatalf("knowledge record or legacy reviewer changed during v12 migration: %+v", gotKnowledge)
	}
	audit, err := store.ListKnowledgeAuditAfter(ctx, service.ID, 0, "create", item.Key, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(audit) != 1 || audit[0].ActorType != "admin" || audit[0].ActorAdminID == nil || *audit[0].ActorAdminID != admin.ID {
		t.Fatalf("legacy knowledge audit changed during v12 migration: %+v", audit)
	}
}
