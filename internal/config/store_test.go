package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/model"
	"github.com/jmoiron/sqlx"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore("") // in-memory
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestServiceCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Create
	svc := &model.ServiceConfig{
		Name:        "testdb",
		Label:       "Test Database",
		Description: "华东区域的订单库",
		Driver:      "postgres",
		DSN:         "postgres://localhost/test",
		Schema:      "public",
		IsActive:    true,
		Pool:        model.DefaultPoolConfig(),
	}
	if err := s.CreateService(ctx, svc); err != nil {
		t.Fatalf("CreateService: %v", err)
	}
	if svc.ID == 0 {
		t.Fatal("expected non-zero ID after create")
	}

	// GetService
	got, err := s.GetService(ctx, svc.ID)
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}
	if got.Name != "testdb" {
		t.Errorf("got name %q, want %q", got.Name, "testdb")
	}
	if got.Driver != "postgres" {
		t.Errorf("got driver %q, want %q", got.Driver, "postgres")
	}
	if got.Description != "华东区域的订单库" {
		t.Errorf("got description %q, want Chinese description round trip", got.Description)
	}

	// GetServiceByName
	got2, err := s.GetServiceByName(ctx, "testdb")
	if err != nil {
		t.Fatalf("GetServiceByName: %v", err)
	}
	if got2.ID != svc.ID {
		t.Errorf("got ID %d, want %d", got2.ID, svc.ID)
	}

	// ListServices
	list, err := s.ListServices(ctx)
	if err != nil {
		t.Fatalf("ListServices: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("got %d services, want 1", len(list))
	}

	// Update
	svc.Label = "Updated Label"
	svc.Description = ""
	if err := s.UpdateService(ctx, svc); err != nil {
		t.Fatalf("UpdateService: %v", err)
	}
	got3, _ := s.GetService(ctx, svc.ID)
	if got3.Label != "Updated Label" {
		t.Errorf("got label %q, want %q", got3.Label, "Updated Label")
	}
	if got3.Description != "" {
		t.Errorf("got description %q, want cleared description", got3.Description)
	}

	// Delete
	if err := s.DeleteService(ctx, svc.ID); err != nil {
		t.Fatalf("DeleteService: %v", err)
	}
	_, err = s.GetService(ctx, svc.ID)
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestRoleCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	role := &model.Role{
		Name:        "readonly",
		Description: "Read-only access",
		IsActive:    true,
	}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if role.ID == 0 {
		t.Fatal("expected non-zero ID")
	}

	// Set access rules
	access := []model.RoleAccess{
		{
			ServiceName:   "*",
			Component:     "_table/*",
			VerbMask:      model.VerbGet,
			RequestorMask: model.RequestorAPI,
			Filters:       []model.Filter{},
			FilterOp:      "AND",
		},
	}
	if err := s.SetRoleAccess(ctx, role.ID, access); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	// Get role with access
	got, err := s.GetRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetRole: %v", err)
	}
	if got.Name != "readonly" {
		t.Errorf("got name %q, want %q", got.Name, "readonly")
	}
	if len(got.Access) != 1 {
		t.Fatalf("got %d access rules, want 1", len(got.Access))
	}
	if got.Access[0].VerbMask != model.VerbGet {
		t.Errorf("got verb mask %d, want %d", got.Access[0].VerbMask, model.VerbGet)
	}

	// List roles
	roles, err := s.ListRoles(ctx)
	if err != nil {
		t.Fatalf("ListRoles: %v", err)
	}
	if len(roles) != 1 {
		t.Errorf("got %d roles, want 1", len(roles))
	}

	// Deactivate and permanently delete. Audit rows require an admin actor.
	role.IsActive = false
	if err := s.UpdateRole(ctx, role); err != nil {
		t.Fatalf("UpdateRole before delete: %v", err)
	}
	admin := &model.Admin{Email: "deleter@example.com", PasswordHash: HashAPIKey("password"), Name: "Deleter", IsActive: true}
	if err := s.CreateAdmin(ctx, admin); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}
	if err := s.PermanentlyDeleteRole(ctx, role.ID, admin.ID); err != nil {
		t.Fatalf("PermanentlyDeleteRole: %v", err)
	}
	var remainingAccess int
	if err := s.db.GetContext(ctx, &remainingAccess, "SELECT COUNT(*) FROM role_access WHERE role_id = ?", role.ID); err != nil {
		t.Fatalf("count role access after delete: %v", err)
	}
	if remainingAccess != 0 {
		t.Errorf("role_access rows remain after successful role deletion: %d", remainingAccess)
	}
}

func TestPermanentlyDeleteRoleGuards(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	admin := &model.Admin{Email: "auditor@example.com", PasswordHash: HashAPIKey("password"), Name: "Auditor", IsActive: true}
	if err := s.CreateAdmin(ctx, admin); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	role := &model.Role{Name: "guarded", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	if err := s.PermanentlyDeleteRole(ctx, role.ID, admin.ID); !errors.Is(err, ErrRoleMustBeInactive) {
		t.Fatalf("active role deletion error = %v, want ErrRoleMustBeInactive", err)
	}
	role.IsActive = false
	if err := s.UpdateRole(ctx, role); err != nil {
		t.Fatalf("deactivate role: %v", err)
	}
	key := &model.APIKey{KeyHash: HashAPIKey("faucet_role_dependency"), KeyPrefix: "faucet_r", Label: "Dependency", RoleID: role.ID, IsActive: false}
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("create revoked key: %v", err)
	}
	if err := s.PermanentlyDeleteRole(ctx, role.ID, admin.ID); !errors.Is(err, ErrRoleHasAPIKeys) {
		t.Fatalf("role with revoked key deletion error = %v, want ErrRoleHasAPIKeys", err)
	}
	if err := s.PermanentlyDeleteRole(ctx, role.ID, 0); !errors.Is(err, ErrDeletionActorRequired) {
		t.Fatalf("missing audit actor error = %v, want ErrDeletionActorRequired", err)
	}
	if err := s.PermanentlyDeleteAPIKey(ctx, key.ID, admin.ID); err != nil {
		t.Fatalf("delete revoked dependency key: %v", err)
	}
	if err := s.PermanentlyDeleteRole(ctx, role.ID, admin.ID); err != nil {
		t.Fatalf("delete role after key removal: %v", err)
	}
	var roleAudit struct {
		ActorID int64  `db:"actor_admin_id"`
		Action  string `db:"action"`
		Name    string `db:"resource_name"`
	}
	if err := s.db.GetContext(ctx, &roleAudit, `SELECT actor_admin_id, action, resource_name FROM system_deletion_audit WHERE action = 'role_permanently_deleted'`); err != nil {
		t.Fatalf("read role deletion audit: %v", err)
	}
	if roleAudit.ActorID != admin.ID || roleAudit.Action != "role_permanently_deleted" || roleAudit.Name != role.Name {
		t.Errorf("role deletion audit = %+v", roleAudit)
	}
}

func TestPermanentlyDeleteAPIKeyAuditOmitsKeyMaterial(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	admin := &model.Admin{Email: "keyauditor@example.com", PasswordHash: HashAPIKey("password"), Name: "Key Auditor", IsActive: true}
	if err := s.CreateAdmin(ctx, admin); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	role := &model.Role{Name: "audit-role", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	const rawKey = "faucet_key_audit_secret_not_to_log"
	key := &model.APIKey{
		KeyHash: HashAPIKey(rawKey), KeyPrefix: "faucet_a", Label: "Audit target",
		RoleID: role.ID, IsActive: false,
	}
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("create revoked key: %v", err)
	}
	if err := s.PermanentlyDeleteAPIKey(ctx, key.ID, admin.ID); err != nil {
		t.Fatalf("permanently delete key: %v", err)
	}
	var audit struct {
		ActorID    int64  `db:"actor_admin_id"`
		Action     string `db:"action"`
		ResourceID int64  `db:"resource_id"`
		Name       string `db:"resource_name"`
		Prefix     string `db:"key_prefix"`
	}
	if err := s.db.GetContext(ctx, &audit, `SELECT actor_admin_id, action, resource_id, resource_name, key_prefix FROM system_deletion_audit WHERE action = 'api_key_permanently_deleted'`); err != nil {
		t.Fatalf("read API key deletion audit: %v", err)
	}
	if audit.ActorID != admin.ID || audit.Action != "api_key_permanently_deleted" || audit.ResourceID != key.ID || audit.Name != key.Label || audit.Prefix != key.KeyPrefix {
		t.Errorf("API key deletion audit = %+v", audit)
	}
	if strings.Contains(fmt.Sprintf("%+v", audit), rawKey) || strings.Contains(fmt.Sprintf("%+v", audit), key.KeyHash) {
		t.Fatal("API key deletion audit contains key material")
	}
	var columns []string
	if err := s.db.SelectContext(ctx, &columns, "SELECT name FROM pragma_table_info('system_deletion_audit')"); err != nil {
		t.Fatalf("read audit schema: %v", err)
	}
	for _, col := range columns {
		if col == "key_hash" || col == "api_key" || col == "secret" {
			t.Errorf("audit schema contains secret column %q", col)
		}
	}
}

func TestPermanentlyDeleteAPIKeyRejectsActiveIncludingExpired(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Name: "key-state", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	key := &model.APIKey{
		KeyHash: HashAPIKey("faucet_expired_but_enabled"), KeyPrefix: "faucet_e", Label: "Expired but enabled",
		RoleID: role.ID, IsActive: true,
	}
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("create key: %v", err)
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE api_keys SET expires_at = ? WHERE id = ?", time.Now().Add(-24*time.Hour), key.ID); err != nil {
		t.Fatalf("expire key: %v", err)
	}
	if err := s.PermanentlyDeleteAPIKey(ctx, key.ID, 1); !errors.Is(err, ErrAPIKeyMustBeRevoked) {
		t.Fatalf("expired active key deletion error = %v, want ErrAPIKeyMustBeRevoked", err)
	}
	if err := s.PermanentlyDeleteAPIKey(ctx, key.ID, 0); !errors.Is(err, ErrDeletionActorRequired) {
		t.Fatalf("missing audit actor error = %v, want ErrDeletionActorRequired", err)
	}
}

func TestConcurrentRoleDeleteAndAPIKeyCreate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Name: "concurrent", IsActive: false}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("create role: %v", err)
	}
	const raw = "faucet_concurrent_key_creation"
	key := &model.APIKey{KeyHash: HashAPIKey(raw), KeyPrefix: "faucet_c", Label: "Concurrent", RoleID: role.ID, IsActive: true}
	start := make(chan struct{})
	var wg sync.WaitGroup
	var createErr, deleteErr error
	wg.Add(2)
	go func() { defer wg.Done(); <-start; createErr = s.CreateAPIKey(ctx, key) }()
	go func() { defer wg.Done(); <-start; deleteErr = s.PermanentlyDeleteRole(ctx, role.ID, 1) }()
	close(start)
	wg.Wait()

	switch {
	case deleteErr == nil:
		if createErr == nil {
			t.Fatal("role delete and API key create both succeeded")
		}
		if _, err := s.GetRole(ctx, role.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("role should be deleted when delete wins; lookup error = %v", err)
		}
		if _, err := s.GetAPIKeyByHash(ctx, HashAPIKey(raw)); !errors.Is(err, ErrNotFound) {
			t.Fatalf("key should not exist when role delete wins; lookup error = %v", err)
		}
	case errors.Is(deleteErr, ErrRoleHasAPIKeys) && createErr == nil:
		if _, err := s.GetRole(ctx, role.ID); err != nil {
			t.Fatalf("role should survive when key creation wins: %v", err)
		}
		if _, err := s.GetAPIKeyByHash(ctx, HashAPIKey(raw)); err != nil {
			t.Fatalf("key should survive when key creation wins: %v", err)
		}
	default:
		t.Fatalf("unexpected concurrent outcome: create=%v delete=%v", createErr, deleteErr)
	}
}

func TestAdminCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// HasAnyAdmin - should be false initially
	has, err := s.HasAnyAdmin(ctx)
	if err != nil {
		t.Fatalf("HasAnyAdmin: %v", err)
	}
	if has {
		t.Error("expected no admins initially")
	}

	admin := &model.Admin{
		Email:        "admin@example.com",
		PasswordHash: "$2a$10$fakehash",
		Name:         "Test Admin",
		IsActive:     true,
		IsSuperAdmin: true,
	}
	if err := s.CreateAdmin(ctx, admin); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	// HasAnyAdmin - should be true now
	has, err = s.HasAnyAdmin(ctx)
	if err != nil {
		t.Fatalf("HasAnyAdmin: %v", err)
	}
	if !has {
		t.Error("expected admin to exist")
	}

	// GetAdminByEmail
	got, err := s.GetAdminByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatalf("GetAdminByEmail: %v", err)
	}
	if got.Name != "Test Admin" {
		t.Errorf("got name %q, want %q", got.Name, "Test Admin")
	}

	// UpdateAdminLastLogin
	if err := s.UpdateAdminLastLogin(ctx, admin.ID); err != nil {
		t.Fatalf("UpdateAdminLastLogin: %v", err)
	}

	// ListAdmins
	admins, err := s.ListAdmins(ctx)
	if err != nil {
		t.Fatalf("ListAdmins: %v", err)
	}
	if len(admins) != 1 {
		t.Errorf("got %d admins, want 1", len(admins))
	}
}

func TestAPIKeyCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Need a role first
	role := &model.Role{Name: "testrole", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	rawKey := "faucet_key_abc123def456"
	hash := HashAPIKey(rawKey)

	key := &model.APIKey{
		KeyHash:     hash,
		KeyPrefix:   rawKey[:8],
		Label:       "Test Key",
		Description: "财务报表只读密钥",
		RoleID:      role.ID,
		IsActive:    true,
	}
	expiresAt := time.Now().UTC().Add(24 * time.Hour)
	key.ExpiresAt = &expiresAt
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// GetAPIKeyByHash
	got, err := s.GetAPIKeyByHash(ctx, hash)
	if err != nil {
		t.Fatalf("GetAPIKeyByHash: %v", err)
	}
	if got.Label != "Test Key" {
		t.Errorf("got label %q, want %q", got.Label, "Test Key")
	}
	if got.Description != "财务报表只读密钥" {
		t.Errorf("got description %q, want Chinese description", got.Description)
	}
	if got.RoleID != role.ID {
		t.Errorf("got role ID %d, want %d", got.RoleID, role.ID)
	}

	// ListAPIKeys
	keys, err := s.ListAPIKeys(ctx)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 1 {
		t.Errorf("got %d keys, want 1", len(keys))
	}

	// Updating display metadata must keep the secret identity and authorization intact.
	got.Label = "Renamed finance key"
	got.Description = "华东财务团队的月报密钥"
	if err := s.UpdateAPIKeyDetails(ctx, got); err != nil {
		t.Fatalf("UpdateAPIKeyDetails: %v", err)
	}
	updated, err := s.GetAPIKeyByID(ctx, key.ID)
	if err != nil {
		t.Fatalf("GetAPIKeyByID: %v", err)
	}
	if updated.Label != "Renamed finance key" || updated.Description != "华东财务团队的月报密钥" {
		t.Errorf("updated key metadata = (%q, %q)", updated.Label, updated.Description)
	}
	if updated.ID != key.ID || updated.KeyHash != hash || updated.KeyPrefix != key.KeyPrefix || updated.RoleID != role.ID || !updated.IsActive || updated.ExpiresAt == nil || !updated.ExpiresAt.Equal(expiresAt) {
		t.Errorf("metadata edit changed key identity or authorization: %+v", updated)
	}

	// UpdateAPIKeyLastUsed
	if err := s.UpdateAPIKeyLastUsed(ctx, key.ID); err != nil {
		t.Fatalf("UpdateAPIKeyLastUsed: %v", err)
	}

	// Revoke
	if err := s.RevokeAPIKey(ctx, key.ID); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}
	got2, _ := s.GetAPIKeyByHash(ctx, hash)
	if got2.IsActive {
		t.Error("expected key to be revoked (inactive)")
	}
}

func TestGetRoleByName(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Create a role with access rules.
	role := &model.Role{
		Name:        "editor",
		Description: "Can edit things",
		IsActive:    true,
	}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	// Set access rules so we can verify they're returned.
	access := []model.RoleAccess{
		{
			ServiceName:   "mydb",
			Component:     "_table/*",
			VerbMask:      model.VerbGet | model.VerbPost,
			RequestorMask: model.RequestorAPI,
			Filters:       []model.Filter{},
			FilterOp:      "AND",
		},
	}
	if err := s.SetRoleAccess(ctx, role.ID, access); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	// Get by name - should succeed.
	got, err := s.GetRoleByName(ctx, "editor")
	if err != nil {
		t.Fatalf("GetRoleByName: %v", err)
	}
	if got.ID != role.ID {
		t.Errorf("got ID %d, want %d", got.ID, role.ID)
	}
	if got.Name != "editor" {
		t.Errorf("got name %q, want %q", got.Name, "editor")
	}
	if got.Description != "Can edit things" {
		t.Errorf("got description %q, want %q", got.Description, "Can edit things")
	}
	if !got.IsActive {
		t.Error("expected is_active = true")
	}

	// Verify access rules are loaded.
	if len(got.Access) != 1 {
		t.Fatalf("got %d access rules, want 1", len(got.Access))
	}
	if got.Access[0].ServiceName != "mydb" {
		t.Errorf("access[0].ServiceName = %q, want %q", got.Access[0].ServiceName, "mydb")
	}
	if got.Access[0].VerbMask != model.VerbGet|model.VerbPost {
		t.Errorf("access[0].VerbMask = %d, want %d", got.Access[0].VerbMask, model.VerbGet|model.VerbPost)
	}

	// Get by name - not found.
	_, err = s.GetRoleByName(ctx, "nonexistent")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestRevokeAPIKeyByPrefix(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Need a role first.
	role := &model.Role{Name: "prefixtest", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	rawKey := "faucet_prefixtest_key_abcdef1234"
	hash := HashAPIKey(rawKey)
	prefix := rawKey[:15]

	key := &model.APIKey{
		KeyHash:   hash,
		KeyPrefix: prefix,
		Label:     "Prefix Test Key",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// Revoke by prefix - should succeed.
	if err := s.RevokeAPIKeyByPrefix(ctx, prefix); err != nil {
		t.Fatalf("RevokeAPIKeyByPrefix: %v", err)
	}

	// Verify the key is now inactive.
	got, err := s.GetAPIKeyByHash(ctx, hash)
	if err != nil {
		t.Fatalf("GetAPIKeyByHash: %v", err)
	}
	if got.IsActive {
		t.Error("expected key to be revoked (inactive)")
	}

	// Revoking again should return ErrNotFound (already inactive).
	err = s.RevokeAPIKeyByPrefix(ctx, prefix)
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound on second revoke, got %v", err)
	}

	// Revoking a nonexistent prefix should return ErrNotFound.
	err = s.RevokeAPIKeyByPrefix(ctx, "nonexistent_pfx")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound for unknown prefix, got %v", err)
	}
}

func TestRevokeAPIKeyByPrefix_MultipleKeys(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	role := &model.Role{Name: "multipfx", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	// Create two keys with different prefixes.
	key1 := &model.APIKey{
		KeyHash:   HashAPIKey("faucet_key1_xxxxxxxxxx"),
		KeyPrefix: "faucet_key1_xxx",
		Label:     "Key 1",
		RoleID:    role.ID,
		IsActive:  true,
	}
	key2 := &model.APIKey{
		KeyHash:   HashAPIKey("faucet_key2_yyyyyyyyyy"),
		KeyPrefix: "faucet_key2_yyy",
		Label:     "Key 2",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := s.CreateAPIKey(ctx, key1); err != nil {
		t.Fatalf("CreateAPIKey key1: %v", err)
	}
	if err := s.CreateAPIKey(ctx, key2); err != nil {
		t.Fatalf("CreateAPIKey key2: %v", err)
	}

	// Revoke key1 by prefix - key2 should remain active.
	if err := s.RevokeAPIKeyByPrefix(ctx, "faucet_key1_xxx"); err != nil {
		t.Fatalf("RevokeAPIKeyByPrefix: %v", err)
	}

	got1, _ := s.GetAPIKeyByHash(ctx, key1.KeyHash)
	if got1.IsActive {
		t.Error("key1 should be inactive")
	}

	got2, _ := s.GetAPIKeyByHash(ctx, key2.KeyHash)
	if !got2.IsActive {
		t.Error("key2 should still be active")
	}
}

func TestHashAPIKey(t *testing.T) {
	hash1 := HashAPIKey("test-key-123")
	hash2 := HashAPIKey("test-key-123")
	hash3 := HashAPIKey("different-key")

	if hash1 != hash2 {
		t.Error("same input should produce same hash")
	}
	if hash1 == hash3 {
		t.Error("different input should produce different hash")
	}
	if len(hash1) != 64 { // SHA-256 hex = 64 chars
		t.Errorf("hash length %d, want 64", len(hash1))
	}
}

func TestSettingsCRUD(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	// Get nonexistent key returns ErrNotFound
	_, err := s.GetSetting(ctx, "nonexistent")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}

	// Set and get
	if err := s.SetSetting(ctx, "telemetry.enabled", "true"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	val, err := s.GetSetting(ctx, "telemetry.enabled")
	if err != nil {
		t.Fatalf("GetSetting: %v", err)
	}
	if val != "true" {
		t.Errorf("got %q, want %q", val, "true")
	}

	// Upsert (overwrite)
	if err := s.SetSetting(ctx, "telemetry.enabled", "false"); err != nil {
		t.Fatalf("SetSetting upsert: %v", err)
	}
	val, err = s.GetSetting(ctx, "telemetry.enabled")
	if err != nil {
		t.Fatalf("GetSetting after upsert: %v", err)
	}
	if val != "false" {
		t.Errorf("got %q, want %q", val, "false")
	}

	// ListSettings
	if err := s.SetSetting(ctx, "instance_id", "abc-123"); err != nil {
		t.Fatalf("SetSetting instance_id: %v", err)
	}
	settings, err := s.ListSettings(ctx)
	if err != nil {
		t.Fatalf("ListSettings: %v", err)
	}
	if len(settings) != 2 {
		t.Errorf("expected 2 settings, got %d", len(settings))
	}
	if settings["instance_id"] != "abc-123" {
		t.Errorf("instance_id: got %q, want %q", settings["instance_id"], "abc-123")
	}

	// Delete
	if err := s.DeleteSetting(ctx, "instance_id"); err != nil {
		t.Fatalf("DeleteSetting: %v", err)
	}
	_, err = s.GetSetting(ctx, "instance_id")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound after delete, got %v", err)
	}

	// Delete nonexistent
	err = s.DeleteSetting(ctx, "nope")
	if err != ErrNotFound {
		t.Errorf("expected ErrNotFound on delete nonexistent, got %v", err)
	}
}

func TestPoolConfigRoundTrip(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	pool := model.PoolConfig{
		MaxOpenConns:    50,
		MaxIdleConns:    10,
		ConnMaxLifetime: 10 * time.Minute,
		ConnMaxIdleTime: 2 * time.Minute,
	}

	svc := &model.ServiceConfig{
		Name:              "pooltest",
		Driver:            "postgres",
		DSN:               "postgres://localhost/test",
		Schema:            "public",
		IsActive:          true,
		Pool:              pool,
		Timeouts:          model.TimeoutConfig{ConnectTimeout: 10 * time.Second, DefaultQueryTimeout: 45 * time.Second, MaxQueryTimeout: 90 * time.Second},
		PoolConfigVersion: 1,
	}
	if err := s.CreateService(ctx, svc); err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	got, err := s.GetService(ctx, svc.ID)
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	if got.Pool.MaxOpenConns != 50 {
		t.Errorf("MaxOpenConns: got %d, want 50", got.Pool.MaxOpenConns)
	}
	if got.Pool.MaxIdleConns != 10 {
		t.Errorf("MaxIdleConns: got %d, want 10", got.Pool.MaxIdleConns)
	}
	if got.Pool.ConnMaxLifetime != 10*time.Minute {
		t.Errorf("ConnMaxLifetime: got %v, want 10m", got.Pool.ConnMaxLifetime)
	}
	if got.Timeouts.ConnectTimeout != 10*time.Second || got.Timeouts.DefaultQueryTimeout != 45*time.Second || got.Timeouts.MaxQueryTimeout != 90*time.Second {
		t.Errorf("timeout round trip mismatch: %+v", got.Timeouts)
	}
	if got.PoolConfigVersion != 1 {
		t.Fatalf("pool config version = %d, want 1", got.PoolConfigVersion)
	}
	if err := s.migrate(); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	again, err := s.GetService(ctx, svc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Pool != got.Pool || again.Timeouts != got.Timeouts {
		t.Fatalf("repeated migration changed persisted resource config: pool=%+v timeout=%+v", again.Pool, again.Timeouts)
	}
}

func TestV6MigrationRollbackRequiresPreUpgradeDatabaseBackup(t *testing.T) {
	dataDir := t.TempDir()
	s, err := NewStore(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	svc := &model.ServiceConfig{
		Name: "rollback", Driver: "postgres", DSN: "postgres://localhost/test", Schema: "public", IsActive: true,
		Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("postgres"), PoolConfigVersion: 1,
	}
	if err := s.CreateService(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dataDir, "faucet.db")
	legacyDB, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"description", "pool_config_version", "max_query_timeout_ms", "default_query_timeout_ms", "connect_timeout_ms"} {
		if _, err := legacyDB.Exec("ALTER TABLE services DROP COLUMN " + column); err != nil {
			_ = legacyDB.Close()
			t.Fatalf("prepare .6.3 schema without %s: %v", column, err)
		}
	}
	if _, err := legacyDB.Exec("ALTER TABLE api_keys DROP COLUMN description"); err != nil {
		_ = legacyDB.Close()
		t.Fatalf("prepare .6.3 api_keys schema without description: %v", err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatal(err)
	}
	preUpgrade, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	upgraded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("run .6.4 migrations: %v", err)
	}
	if _, err := upgraded.GetServiceByName(context.Background(), svc.Name); err != nil {
		t.Fatalf("read migrated service: %v", err)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}

	// The .6.3 serviceRow is intentionally modeled with its baseline columns.
	// SELECT * against the migrated table fails until the pre-upgrade DB is
	// restored; this is why rollback is EXE plus a consistent Data backup.
	type serviceRow63 struct {
		ID                int64     `db:"id"`
		Name              string    `db:"name"`
		Label             string    `db:"label"`
		Driver            string    `db:"driver"`
		DSN               string    `db:"dsn"`
		PrivateKeyPath    string    `db:"private_key_path"`
		SchemaName        string    `db:"schema_name"`
		ReadOnly          bool      `db:"read_only"`
		RawSQLAllowed     bool      `db:"raw_sql_allowed"`
		IsActive          bool      `db:"is_active"`
		SchemaLock        string    `db:"schema_lock"`
		MaxOpenConns      int       `db:"max_open_conns"`
		MaxIdleConns      int       `db:"max_idle_conns"`
		ConnMaxLifetimeMs int64     `db:"conn_max_lifetime_ms"`
		ConnMaxIdleTimeMs int64     `db:"conn_max_idle_time_ms"`
		CreatedAt         time.Time `db:"created_at"`
		UpdatedAt         time.Time `db:"updated_at"`
	}
	newDB, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var legacyRow serviceRow63
	err = newDB.Get(&legacyRow, "SELECT * FROM services WHERE id = ?", svc.ID)
	_ = newDB.Close()
	if err == nil || !strings.Contains(err.Error(), "missing destination name") {
		t.Fatalf(".6.3 scan against migrated schema error=%v, want missing-column mapping error", err)
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(dbPath + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dbPath, preUpgrade, 0600); err != nil {
		t.Fatal(err)
	}
	restoredDB, err := sqlx.Connect("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	if err := restoredDB.Get(&legacyRow, "SELECT * FROM services WHERE id = ?", svc.ID); err != nil {
		t.Fatalf(".6.3 scan after restoring pre-upgrade DB backup: %v", err)
	}
}

func TestSetRoleAccess_NormalizesEmptyPatterns(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()

	role := &model.Role{Name: "normalized", IsActive: true}
	if err := s.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	// Empty service/component mean "everything" and an empty filter_op
	// means AND; the stored rule must say so explicitly.
	err := s.SetRoleAccess(ctx, role.ID, []model.RoleAccess{
		{ServiceName: "", Component: "", VerbMask: model.VerbGet},
		{ServiceName: "   ", Component: " ", VerbMask: model.VerbPost, FilterOp: "OR"},
	})
	if err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	got, err := s.GetRoleAccess(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetRoleAccess: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d rules, want 2", len(got))
	}
	for i, a := range got {
		if a.ID == 0 {
			t.Errorf("rule %d: ID = 0, want assigned", i)
		}
		if a.RoleID != role.ID {
			t.Errorf("rule %d: RoleID = %d, want %d", i, a.RoleID, role.ID)
		}
		if a.ServiceName != "*" {
			t.Errorf("rule %d: ServiceName = %q, want \"*\"", i, a.ServiceName)
		}
		if a.Component != "*" {
			t.Errorf("rule %d: Component = %q, want \"*\"", i, a.Component)
		}
	}
	if got[0].FilterOp != "AND" {
		t.Errorf("rule 0: FilterOp = %q, want AND (default)", got[0].FilterOp)
	}
	if got[1].FilterOp != "OR" {
		t.Errorf("rule 1: FilterOp = %q, want OR (explicit value preserved)", got[1].FilterOp)
	}
}

func TestUpdateRoleConfigurationIsAtomicOptimisticAndAudited(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Name: "audited-role", Description: "reader", IsActive: true, Access: []model.RoleAccess{{ServiceName: "erp", Component: "_table/customers", VerbMask: model.VerbGet}}}
	if err := s.CreateRoleWithAccess(ctx, role, 72); err != nil {
		t.Fatalf("CreateRoleWithAccess: %v", err)
	}
	expectedRevision := role.Revision
	updated := &model.Role{ID: role.ID, Name: role.Name, Description: role.Description, IsActive: true}
	newAccess := []model.RoleAccess{{ServiceName: "erp", Component: "_table/orders", VerbMask: model.VerbGet}}
	if err := s.UpdateRoleConfiguration(ctx, updated, newAccess, true, expectedRevision, 73); err != nil {
		t.Fatalf("UpdateRoleConfiguration: %v", err)
	}
	if updated.Revision != expectedRevision+1 || len(updated.Access) != 1 || updated.Access[0].Component != "_table/orders" {
		t.Fatalf("updated role response is inconsistent: %+v", updated)
	}
	var actorID int64
	var action, beforeJSON, afterJSON string
	if err := s.db.QueryRowx(`SELECT actor_admin_id, action, before_json, after_json FROM system_rbac_audit WHERE resource_type='role' AND resource_id=? ORDER BY id DESC LIMIT 1`, role.ID).Scan(&actorID, &action, &beforeJSON, &afterJSON); err != nil {
		t.Fatalf("read role audit: %v", err)
	}
	if actorID != 73 || action != "role_permissions_changed" || !strings.Contains(beforeJSON, "_table/customers") || !strings.Contains(afterJSON, "_table/orders") {
		t.Fatalf("incorrect role audit: actor=%d action=%q before=%s after=%s", actorID, action, beforeJSON, afterJSON)
	}

	stale := &model.Role{ID: role.ID, Name: "must-not-win", IsActive: true}
	if err := s.UpdateRoleConfiguration(ctx, stale, []model.RoleAccess{{ServiceName: "erp", Component: "_table/payroll", VerbMask: model.VerbGet}}, true, expectedRevision, 74); !errors.Is(err, ErrRoleRevisionConflict) {
		t.Fatalf("stale role update error = %v, want ErrRoleRevisionConflict", err)
	}
	stored, err := s.GetRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetRole after conflict: %v", err)
	}
	if stored.Name != role.Name || stored.Revision != expectedRevision+1 || len(stored.Access) != 1 || stored.Access[0].Component != "_table/orders" {
		t.Fatalf("conflicted transaction changed role state: %+v", stored)
	}
	var auditCount int
	if err := s.db.Get(&auditCount, `SELECT COUNT(*) FROM system_rbac_audit WHERE resource_type='role' AND resource_id=?`, role.ID); err != nil {
		t.Fatalf("count role audit: %v", err)
	}
	if auditCount != 2 {
		t.Fatalf("audit count after rejected conflict = %d, want create and update records", auditCount)
	}
}

func TestConcurrentRoleConfigurationUpdatesCannotOverwriteEachOther(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	role := &model.Role{Name: "concurrent-role", IsActive: true, Access: []model.RoleAccess{{ServiceName: "erp", Component: "_table/old", VerbMask: model.VerbGet}}}
	if err := s.CreateRoleWithAccess(ctx, role, 70); err != nil {
		t.Fatalf("CreateRoleWithAccess: %v", err)
	}

	start := make(chan struct{})
	errs := make(chan error, 2)
	for _, table := range []string{"first", "second"} {
		table := table
		go func() {
			<-start
			update := &model.Role{ID: role.ID, Name: role.Name, Description: table, IsActive: true}
			errs <- s.UpdateRoleConfiguration(ctx, update, []model.RoleAccess{{ServiceName: "erp", Component: "_table/" + table, VerbMask: model.VerbGet}}, true, role.Revision, 71)
		}()
	}
	close(start)

	successes := 0
	for i := 0; i < 2; i++ {
		if err := <-errs; err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("successful concurrent saves = %d, want exactly one", successes)
	}

	stored, err := s.GetRole(ctx, role.ID)
	if err != nil {
		t.Fatalf("GetRole after concurrent saves: %v", err)
	}
	if stored.Revision != role.Revision+1 || len(stored.Access) != 1 {
		t.Fatalf("concurrent saves left inconsistent role state: %+v", stored)
	}
	if stored.Description != "first" && stored.Description != "second" {
		t.Fatalf("role description does not match a committed editor: %q", stored.Description)
	}
	if stored.Access[0].Component != "_table/"+stored.Description {
		t.Fatalf("committed description and permissions came from different editors: %+v", stored)
	}
}

func TestUpdateAPIKeyAdminFieldsAuditsOnlyNonSecretRoleIDs(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	roleA := &model.Role{Name: "key-role-a", IsActive: true}
	roleB := &model.Role{Name: "key-role-b", IsActive: true}
	if err := s.CreateRole(ctx, roleA); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateRole(ctx, roleB); err != nil {
		t.Fatal(err)
	}
	rawKey := "faucet_store_role_audit_nonsecret_00001"
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	key := &model.APIKey{KeyHash: HashAPIKey(rawKey), KeyPrefix: rawKey[:15], Label: "client", RoleID: roleA.ID, IsActive: true, ExpiresAt: &expiry}
	if err := s.CreateAPIKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	newRoleID, expectedRoleID := roleB.ID, roleA.ID
	newLabel := "client v2"
	updated, err := s.UpdateAPIKeyAdminFields(ctx, key.ID, &newLabel, nil, &newRoleID, &expectedRoleID, 91)
	if err != nil {
		t.Fatalf("UpdateAPIKeyAdminFields: %v", err)
	}
	if updated.ID != key.ID || updated.KeyHash != key.KeyHash || updated.RoleID != roleB.ID || updated.Label != newLabel || !updated.IsActive || updated.ExpiresAt == nil || !updated.ExpiresAt.Equal(expiry) || !updated.CreatedAt.Equal(key.CreatedAt) {
		t.Fatalf("role edit changed key identity/state: %+v", updated)
	}
	var actorID int64
	var action, beforeJSON, afterJSON, label string
	if err := s.db.QueryRowx(`SELECT actor_admin_id, action, resource_label, before_json, after_json FROM system_rbac_audit WHERE resource_type='api_key' AND resource_id=?`, key.ID).Scan(&actorID, &action, &label, &beforeJSON, &afterJSON); err != nil {
		t.Fatalf("read key role audit: %v", err)
	}
	if actorID != 91 || action != "api_key_role_changed" || label != key.KeyPrefix || !strings.Contains(beforeJSON, fmt.Sprintf(`"role_id":%d`, roleA.ID)) || !strings.Contains(afterJSON, fmt.Sprintf(`"role_id":%d`, roleB.ID)) {
		t.Fatalf("incorrect key-role audit: actor=%d action=%q label=%q before=%s after=%s", actorID, action, label, beforeJSON, afterJSON)
	}
	if strings.Contains(beforeJSON+afterJSON+label, rawKey) || strings.Contains(beforeJSON+afterJSON+label, key.KeyHash) {
		t.Fatal("key role audit contains credential material")
	}
	if err := s.RevokeAPIKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	oldRoleID, expected := roleA.ID, roleB.ID
	updated, err = s.UpdateAPIKeyAdminFields(ctx, key.ID, nil, nil, &oldRoleID, &expected, 91)
	if err != nil {
		t.Fatalf("change revoked key role: %v", err)
	}
	if updated.IsActive || updated.RoleID != roleA.ID {
		t.Fatalf("role update restored a revoked key: %+v", updated)
	}
}

// TestNewStore_FilePragmas verifies that the DSN pragmas are actually
// applied by modernc.org/sqlite (the go-sqlite3 "_journal_mode=WAL" syntax
// was silently ignored).
func TestNewStore_FilePragmas(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { s.Close() })

	var journal string
	if err := s.db.Get(&journal, "PRAGMA journal_mode"); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}

	var busy int
	if err := s.db.Get(&busy, "PRAGMA busy_timeout"); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busy != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busy)
	}

	// synchronous: 1 == NORMAL
	var sync int
	if err := s.db.Get(&sync, "PRAGMA synchronous"); err != nil {
		t.Fatalf("PRAGMA synchronous: %v", err)
	}
	if sync != 1 {
		t.Errorf("synchronous = %d, want 1 (NORMAL)", sync)
	}

	var fk int
	if err := s.db.Get(&fk, "PRAGMA foreign_keys"); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}
}

func TestNewStore_MemoryPragmas(t *testing.T) {
	s := newTestStore(t)

	var busy int
	if err := s.db.Get(&busy, "PRAGMA busy_timeout"); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busy != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busy)
	}
}
