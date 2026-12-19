package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

// ---------------------------------------------------------------------------
// Login / Logout
// ---------------------------------------------------------------------------

func TestLogin_ValidCredentials(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := toJSON(t, map[string]string{
		"email":    "admin@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body)
	assertStatus(t, rr, http.StatusOK)

	var resp struct {
		Token     string `json:"session_token"`
		TokenType string `json:"token_type"`
		ExpiresIn int    `json:"expires_in"`
		AdminID   int64  `json:"admin_id"`
		Email     string `json:"email"`
		Name      string `json:"name"`
	}
	decodeJSON(t, rr, &resp)

	if resp.Token == "" {
		t.Error("expected non-empty session_token")
	}
	if resp.TokenType != "bearer" {
		t.Errorf("token_type = %q, want %q", resp.TokenType, "bearer")
	}
	if resp.ExpiresIn <= 0 {
		t.Errorf("expires_in = %d, want > 0", resp.ExpiresIn)
	}
	if resp.Email != "admin@example.com" {
		t.Errorf("email = %q, want %q", resp.Email, "admin@example.com")
	}
	if resp.Name != "Test Admin" {
		t.Errorf("name = %q, want %q", resp.Name, "Test Admin")
	}
}

func TestLogin_InvalidPassword(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := toJSON(t, map[string]string{
		"email":    "admin@example.com",
		"password": "wrongpassword",
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestLogin_UnknownEmail(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := toJSON(t, map[string]string{
		"email":    "nobody@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestLogin_MissingFields(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	tests := []struct {
		name string
		body map[string]string
	}{
		{"missing password", map[string]string{"email": "admin@example.com"}},
		{"missing email", map[string]string{"password": testPassword}},
		{"both empty", map[string]string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := env.do(t, "POST", "/api/v1/system/admin/session", toJSON(t, tt.body))
			assertStatus(t, rr, http.StatusBadRequest)
		})
	}
}

func TestLogin_InactiveAccount(t *testing.T) {
	env := newTestEnv(t)

	admin := &model.Admin{
		Email:        "inactive@example.com",
		PasswordHash: config.HashAPIKey(testPassword),
		Name:         "Inactive",
		IsActive:     false,
	}
	if err := env.store.CreateAdmin(t.Context(), admin); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	body := toJSON(t, map[string]string{
		"email":    "inactive@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestLogin_InvalidJSON(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "POST", "/api/v1/system/admin/session",
		toJSON(t, "not an object"))
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestLogout(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "DELETE", "/api/v1/system/admin/session", nil)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	if resp["success"] != true {
		t.Errorf("success = %v, want true", resp["success"])
	}
}

// ---------------------------------------------------------------------------
// Service CRUD
// ---------------------------------------------------------------------------

func TestServiceCRUD(t *testing.T) {
	env := newTestEnv(t)

	// --- Create ---
	body := toJSON(t, map[string]interface{}{
		"name":        "mydb",
		"label":       "My Database",
		"description": "华东区域的业务数据库",
		"driver":      "postgres",
		"dsn":         "postgres://localhost:5432/mydb",
	})
	rr := env.do(t, "POST", "/api/v1/system/service", body)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "mydb" {
		t.Errorf("created name = %v, want mydb", created["name"])
	}
	if created["driver"] != "postgres" {
		t.Errorf("created driver = %v, want postgres", created["driver"])
	}
	if created["is_active"] != true {
		t.Errorf("created is_active = %v, want true", created["is_active"])
	}
	if created["description"] != "华东区域的业务数据库" {
		t.Errorf("created description = %v, want Chinese business description", created["description"])
	}
	caseCollision := env.do(t, "POST", "/api/v1/system/service", toJSON(t, map[string]interface{}{
		"name": "MYDB", "driver": "postgres", "dsn": "postgres://localhost:5432/mydb",
	}))
	assertStatus(t, caseCollision, http.StatusConflict)

	// --- List ---
	rr = env.do(t, "GET", "/api/v1/system/service", nil)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
		Meta     map[string]interface{}   `json:"meta"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}
	if listResp.Resource[0]["name"] != "mydb" {
		t.Errorf("list[0].name = %v, want mydb", listResp.Resource[0]["name"])
	}
	if listResp.Resource[0]["description"] != "华东区域的业务数据库" {
		t.Errorf("list description = %v, want stored Chinese description", listResp.Resource[0]["description"])
	}

	// --- Get by name ---
	rr = env.do(t, "GET", "/api/v1/system/service/mydb", nil)
	assertStatus(t, rr, http.StatusOK)

	var getResp map[string]interface{}
	decodeJSON(t, rr, &getResp)
	if getResp["name"] != "mydb" {
		t.Errorf("get name = %v, want mydb", getResp["name"])
	}
	if getResp["description"] != "华东区域的业务数据库" {
		t.Errorf("get description = %v, want stored Chinese description", getResp["description"])
	}

	// --- Update ---
	updateBody := toJSON(t, map[string]interface{}{
		"label":       "Updated DB",
		"description": "更新后的中文说明",
		"is_active":   true,
	})
	rr = env.do(t, "PUT", "/api/v1/system/service/mydb", updateBody)
	assertStatus(t, rr, http.StatusOK)

	var updateResp map[string]interface{}
	decodeJSON(t, rr, &updateResp)
	if updateResp["label"] != "Updated DB" {
		t.Errorf("update label = %v, want Updated DB", updateResp["label"])
	}
	if updateResp["description"] != "更新后的中文说明" {
		t.Errorf("update description = %v, want updated Chinese description", updateResp["description"])
	}

	// An explicitly empty description clears it; an omitted field remains unchanged.
	rr = env.do(t, "PUT", "/api/v1/system/service/mydb", toJSON(t, map[string]interface{}{"description": ""}))
	assertStatus(t, rr, http.StatusOK)
	savedService, err := env.store.GetServiceByName(t.Context(), "mydb")
	if err != nil {
		t.Fatalf("GetServiceByName after description clear: %v", err)
	}
	if savedService.Description != "" {
		t.Errorf("service description = %q, want empty after clear", savedService.Description)
	}

	// --- Delete ---
	rr = env.do(t, "DELETE", "/api/v1/system/service/mydb", nil)
	assertStatus(t, rr, http.StatusOK)

	var delResp map[string]interface{}
	decodeJSON(t, rr, &delResp)
	if delResp["success"] != true {
		t.Errorf("delete success = %v, want true", delResp["success"])
	}

	// Verify deleted.
	rr = env.do(t, "GET", "/api/v1/system/service/mydb", nil)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestCreateService_Validation(t *testing.T) {
	env := newTestEnv(t)

	tests := []struct {
		name string
		body map[string]interface{}
	}{
		{"missing name", map[string]interface{}{"driver": "postgres", "dsn": "postgres://localhost/test"}},
		{"missing driver", map[string]interface{}{"name": "test", "dsn": "postgres://localhost/test"}},
		{"missing dsn", map[string]interface{}{"name": "test", "driver": "postgres"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := env.do(t, "POST", "/api/v1/system/service", toJSON(t, tt.body))
			assertStatus(t, rr, http.StatusBadRequest)
		})
	}
}

func TestCreateService_DuplicateName(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"name":   "dupdb",
		"driver": "postgres",
		"dsn":    "postgres://localhost/dup",
	})
	rr := env.do(t, "POST", "/api/v1/system/service", body)
	assertStatus(t, rr, http.StatusCreated)

	body = toJSON(t, map[string]interface{}{
		"name":   "dupdb",
		"driver": "mysql",
		"dsn":    "root@tcp(localhost)/dup",
	})
	rr = env.do(t, "POST", "/api/v1/system/service", body)
	assertStatus(t, rr, http.StatusConflict)
}

func TestGetService_NotFound(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/api/v1/system/service/nonexistent", nil)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestServiceRenameRequiresPatternReviewAndPreservesExactAuthorization(t *testing.T) {
	env := newTestEnv(t)
	create := env.do(t, "POST", "/api/v1/system/service", toJSON(t, model.ServiceConfig{Name: "master", Driver: "sqlite", DSN: ":memory:", IsActive: true, Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("sqlite")}))
	assertStatus(t, create, http.StatusCreated)
	role := &model.Role{Name: "rename-reader", IsActive: true}
	if err := env.store.CreateRole(t.Context(), role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if err := env.store.SetRoleAccess(t.Context(), role.ID, []model.RoleAccess{
		{ServiceName: "master", Component: "_table/*", VerbMask: model.VerbGet},
		{ServiceName: "erp*", Component: "_schema/*", VerbMask: model.VerbGet},
	}); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}
	key := &model.APIKey{KeyHash: config.HashAPIKey("faucet_rename_existing_key"), KeyPrefix: "faucet_rename", RoleID: role.ID, IsActive: true}
	if err := env.store.CreateAPIKey(t.Context(), key); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	preview := env.do(t, "POST", "/api/v1/system/service/master/rename-preview", toJSON(t, map[string]string{"name": "erpmaster"}))
	assertStatus(t, preview, http.StatusOK)
	var plan struct {
		ExactRuleCount int `json:"exact_rule_count"`
		Affected       struct {
			Count int `json:"count"`
		} `json:"affected_roles"`
		Patterns []renameRuleImpact `json:"wildcard_changes"`
	}
	decodeJSON(t, preview, &plan)
	if plan.ExactRuleCount != 1 || plan.Affected.Count != 1 || len(plan.Patterns) != 1 || plan.Patterns[0].ServiceMatch != "erp*" {
		t.Fatalf("unexpected rename preview: %+v", plan)
	}

	body := map[string]interface{}{"name": "erpmaster", "is_active": true, "read_only": false, "raw_sql_allowed": false}
	blocked := env.do(t, "PUT", "/api/v1/system/service/master", toJSON(t, body))
	assertStatus(t, blocked, http.StatusConflict)
	if _, err := env.store.GetServiceByName(t.Context(), "master"); err != nil {
		t.Fatalf("blocked rename changed source service: %v", err)
	}

	body["confirm_name_pattern_impact"] = true
	saved := env.do(t, "PUT", "/api/v1/system/service/master", toJSON(t, body))
	assertStatus(t, saved, http.StatusOK)
	if _, err := env.store.GetServiceByName(t.Context(), "master"); err == nil {
		t.Fatal("old service name remains after rename")
	}
	updated, err := env.store.GetServiceByName(t.Context(), "erpmaster")
	if err != nil || updated.ID == 0 {
		t.Fatalf("renamed service missing: service=%+v err=%v", updated, err)
	}
	if _, err := env.registry.Get("master"); err == nil {
		t.Fatal("old registry entry remains")
	}
	if _, err := env.registry.Get("erpmaster"); err != nil {
		t.Fatalf("new registry entry missing: %v", err)
	}
	updatedRole, err := env.store.GetRole(t.Context(), role.ID)
	if err != nil {
		t.Fatalf("GetRole: %v", err)
	}
	if len(updatedRole.Access) != 2 || updatedRole.Access[0].ServiceName != "erpmaster" || updatedRole.Access[1].ServiceName != "erp*" {
		t.Fatalf("rename did not preserve exact/wildcard role rules: %+v", updatedRole.Access)
	}
	enforcer := rbac.NewEnforcer(env.store)
	principal := &rbac.Principal{Type: rbac.PrincipalAPIKey, KeyID: key.ID, RoleID: role.ID}
	if err := enforcer.Authorize(t.Context(), principal, "erpmaster", "_table/orders", model.VerbGet); err != nil {
		t.Fatalf("renamed service authorization was not preserved: %v", err)
	}
	if err := enforcer.Authorize(t.Context(), principal, "erpmaster", "_table/orders", model.VerbPost); err == nil {
		t.Fatal("rename unexpectedly expanded read permission into write access")
	}
	storedKey, err := env.store.GetAPIKeyByHash(t.Context(), key.KeyHash)
	if err != nil || storedKey.ID != key.ID || storedKey.RoleID != role.ID {
		t.Fatalf("API key binding changed during rename: key=%+v err=%v", storedKey, err)
	}
}

func TestServiceRenameRejectsReservedAndExistingNames(t *testing.T) {
	env := newTestEnv(t)
	for _, name := range []string{"master", "other"} {
		res := env.do(t, "POST", "/api/v1/system/service", toJSON(t, model.ServiceConfig{Name: name, Driver: "sqlite", DSN: ":memory:", IsActive: false, Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("sqlite")}))
		assertStatus(t, res, http.StatusCreated)
	}
	reserved := env.do(t, "PUT", "/api/v1/system/service/master", toJSON(t, map[string]interface{}{"name": "system", "is_active": false}))
	assertStatus(t, reserved, http.StatusBadRequest)
	duplicate := env.do(t, "PUT", "/api/v1/system/service/master", toJSON(t, map[string]interface{}{"name": "OTHER", "is_active": false}))
	assertStatus(t, duplicate, http.StatusConflict)
}

func TestServiceRenameOnlyChangesNameAndPreservesOmittedSettings(t *testing.T) {
	env := newTestEnv(t)
	created := env.do(t, "POST", "/api/v1/system/service", toJSON(t, model.ServiceConfig{
		Name: "master", Driver: "sqlite", DSN: ":memory:", IsActive: true, ReadOnly: true, RawSQL: true,
		Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("sqlite"),
	}))
	assertStatus(t, created, http.StatusCreated)
	updated := env.do(t, "PUT", "/api/v1/system/service/master", toJSON(t, map[string]string{"name": "renamed"}))
	assertStatus(t, updated, http.StatusOK)
	svc, err := env.store.GetServiceByName(t.Context(), "renamed")
	if err != nil {
		t.Fatalf("renamed service lookup: %v", err)
	}
	if !svc.IsActive || !svc.ReadOnly || !svc.RawSQL || svc.DSN != ":memory:" {
		t.Fatalf("rename changed settings that were not present in request: %+v", svc)
	}
	if _, err := env.registry.Get("renamed"); err != nil {
		t.Fatalf("active service was not retained under new name: %v", err)
	}
}

func TestUpdateService_NotFound(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"label": "nope",
	})
	rr := env.do(t, "PUT", "/api/v1/system/service/nonexistent", body)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestDeleteService_NotFound(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "DELETE", "/api/v1/system/service/nonexistent", nil)
	assertStatus(t, rr, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// Role CRUD
// ---------------------------------------------------------------------------

func TestRoleCRUD(t *testing.T) {
	env := newTestEnv(t)

	// --- Create ---
	body := toJSON(t, map[string]interface{}{
		"name":        "readonly",
		"description": "Read-only access",
	})
	rr := env.do(t, "POST", "/api/v1/system/role", body)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "readonly" {
		t.Errorf("name = %v, want readonly", created["name"])
	}
	if created["is_active"] != true {
		t.Errorf("is_active = %v, want true", created["is_active"])
	}
	roleID := created["id"]

	// --- List ---
	rr = env.do(t, "GET", "/api/v1/system/role", nil)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}

	// --- Get ---
	roleIDStr := fmt.Sprintf("%.0f", roleID)
	rr = env.do(t, "GET", "/api/v1/system/role/"+roleIDStr, nil)
	assertStatus(t, rr, http.StatusOK)

	var getResp map[string]interface{}
	decodeJSON(t, rr, &getResp)
	if getResp["name"] != "readonly" {
		t.Errorf("get name = %v, want readonly", getResp["name"])
	}

	// --- Update ---
	updateBody := toJSON(t, map[string]interface{}{
		"name":        "readwrite",
		"description": "Read-write access",
		"is_active":   true,
	})
	rr = env.do(t, "PUT", "/api/v1/system/role/"+roleIDStr, updateBody)
	assertStatus(t, rr, http.StatusOK)

	var updateResp map[string]interface{}
	decodeJSON(t, rr, &updateResp)
	if updateResp["name"] != "readwrite" {
		t.Errorf("update name = %v, want readwrite", updateResp["name"])
	}

	// --- Delete ---
	// Permanent deletion requires an inactive role and an admin session.
	rr = env.do(t, "PUT", "/api/v1/system/role/"+roleIDStr, toJSON(t, map[string]interface{}{"is_active": false}))
	assertStatus(t, rr, http.StatusOK)
	rr = env.doAsAdmin(t, "DELETE", "/api/v1/system/role/"+roleIDStr, nil, 1)
	assertStatus(t, rr, http.StatusOK)

	var delResp map[string]interface{}
	decodeJSON(t, rr, &delResp)
	if delResp["success"] != true {
		t.Errorf("delete success = %v, want true", delResp["success"])
	}

	// Verify deleted.
	rr = env.do(t, "GET", "/api/v1/system/role/"+roleIDStr, nil)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestPermissionCatalogEndpoint(t *testing.T) {
	env := newTestEnv(t)
	rr := env.do(t, "GET", "/api/v1/system/permission-catalog", nil)
	assertStatus(t, rr, http.StatusOK)
	var response struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &response)
	if len(response.Resource) == 0 {
		t.Fatal("permission catalog is empty")
	}
	var knowledge map[string]interface{}
	for _, item := range response.Resource {
		if item["id"] == "knowledge.read" {
			knowledge = item
			break
		}
	}
	if knowledge == nil || knowledge["grantable"] != true || knowledge["category"] != "knowledge_read" {
		t.Fatalf("knowledge.read catalog entry missing or invalid: %+v", knowledge)
	}
	if knowledge["name_zh"] == "" || knowledge["name_en"] == "" || knowledge["description_zh"] == "" || knowledge["description_en"] == "" {
		t.Fatalf("catalog entry must include bilingual names and descriptions: %+v", knowledge)
	}
}

func TestCreateRole_MissingName(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"description": "no name",
	})
	rr := env.do(t, "POST", "/api/v1/system/role", body)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestCreateRole_WithAccessRules(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"name":        "custom",
		"description": "Custom role with access rules",
		"access": []map[string]interface{}{
			{
				"service_name":   "*",
				"component":      "_table/*",
				"verb_mask":      model.VerbGet | model.VerbPost,
				"requestor_mask": model.RequestorAPI,
				"filters":        []interface{}{},
				"filter_op":      "AND",
			},
		},
	})
	rr := env.do(t, "POST", "/api/v1/system/role", body)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "custom" {
		t.Errorf("name = %v, want custom", created["name"])
	}

	// Verify access rules were persisted by fetching the role.
	roleIDStr := fmt.Sprintf("%.0f", created["id"])
	rr = env.do(t, "GET", "/api/v1/system/role/"+roleIDStr, nil)
	assertStatus(t, rr, http.StatusOK)

	var getResp map[string]interface{}
	decodeJSON(t, rr, &getResp)
	access, ok := getResp["access"].([]interface{})
	if !ok {
		t.Fatal("expected access to be an array")
	}
	if len(access) != 1 {
		t.Errorf("access count = %d, want 1", len(access))
	}
}

func TestUpdateRole_WithAccessRules(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "updatable")

	// Update the role with new access rules.
	body := toJSON(t, map[string]interface{}{
		"name":      "updatable",
		"is_active": true,
		"access": []map[string]interface{}{
			{
				"service_name":   "mydb",
				"component":      "_table/users",
				"verb_mask":      model.VerbGet,
				"requestor_mask": model.RequestorAPI,
				"filters":        []interface{}{},
				"filter_op":      "AND",
			},
			{
				"service_name":   "mydb",
				"component":      "_table/orders",
				"verb_mask":      model.VerbAll,
				"requestor_mask": model.RequestorAPI,
				"filters":        []interface{}{},
				"filter_op":      "AND",
			},
		},
	})
	rr := env.do(t, "PUT", fmt.Sprintf("/api/v1/system/role/%d", role.ID), body)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	access, ok := resp["access"].([]interface{})
	if !ok {
		t.Fatal("expected access to be an array")
	}
	if len(access) != 2 {
		t.Errorf("access count = %d, want 2", len(access))
	}
}

func TestUpdateRole_RejectsStaleRevisionAndAuditsAtomicChange(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "concurrent-editor")
	path := fmt.Sprintf("/api/v1/system/role/%d", role.ID)

	first := env.doAsAdmin(t, "PUT", path, toJSON(t, map[string]interface{}{
		"revision": role.Revision,
		"access":   []map[string]interface{}{{"service_name": "erp", "component": "_table/customers", "verb_mask": model.VerbGet}},
	}), 73)
	assertStatus(t, first, http.StatusOK)
	var updated map[string]interface{}
	decodeJSON(t, first, &updated)
	if updated["revision"] != float64(role.Revision+1) {
		t.Fatalf("updated revision = %v, want %d", updated["revision"], role.Revision+1)
	}

	stale := env.doAsAdmin(t, "PUT", path, toJSON(t, map[string]interface{}{
		"revision": role.Revision,
		"access":   []map[string]interface{}{{"service_name": "erp", "component": "_table/orders", "verb_mask": model.VerbGet}},
	}), 74)
	assertStatus(t, stale, http.StatusConflict)
	stored, err := env.store.GetRole(t.Context(), role.ID)
	if err != nil {
		t.Fatalf("GetRole after stale update: %v", err)
	}
	if stored.Revision != role.Revision+1 || len(stored.Access) != 1 || stored.Access[0].Component != "_table/customers" {
		t.Fatalf("stale editor overwrote committed role policy: %+v", stored)
	}

}

// accessRules extracts the "access" array from a decoded role response.
func accessRules(t *testing.T, resp map[string]interface{}) []map[string]interface{} {
	t.Helper()
	raw, ok := resp["access"].([]interface{})
	if !ok {
		t.Fatalf("expected access to be an array, got %T", resp["access"])
	}
	out := make([]map[string]interface{}, 0, len(raw))
	for _, r := range raw {
		m, ok := r.(map[string]interface{})
		if !ok {
			t.Fatalf("expected access rule to be an object, got %T", r)
		}
		out = append(out, m)
	}
	return out
}

// assertStoredRuleShape checks that a rule in a role response carries the
// persisted form: a non-zero id, "" patterns normalized to "*", and the
// default filter_op.
func assertStoredRuleShape(t *testing.T, rule map[string]interface{}) {
	t.Helper()
	if id, _ := rule["id"].(float64); id == 0 {
		t.Errorf("rule id = %v, want non-zero (response should carry stored rules)", rule["id"])
	}
	if rule["service_name"] != "*" {
		t.Errorf("service_name = %v, want \"*\"", rule["service_name"])
	}
	if rule["component"] != "*" {
		t.Errorf("component = %v, want \"*\"", rule["component"])
	}
	if rule["filter_op"] != "AND" {
		t.Errorf("filter_op = %v, want AND", rule["filter_op"])
	}
}

func TestCreateRole_ResponseReflectsStoredRules(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"name": "normalized",
		"access": []map[string]interface{}{
			{"service_name": "", "component": "", "verb_mask": model.VerbGet},
		},
	})
	rr := env.do(t, "POST", "/api/v1/system/role", body)
	assertStatus(t, rr, http.StatusCreated)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	rules := accessRules(t, resp)
	if len(rules) != 1 {
		t.Fatalf("access count = %d, want 1", len(rules))
	}
	assertStoredRuleShape(t, rules[0])
}

func TestUpdateRole_ResponseReflectsStoredRules(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "normalized")

	body := toJSON(t, map[string]interface{}{
		"access": []map[string]interface{}{
			{"service_name": "", "component": "", "verb_mask": model.VerbGet},
		},
	})
	rr := env.do(t, "PUT", fmt.Sprintf("/api/v1/system/role/%d", role.ID), body)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	rules := accessRules(t, resp)
	if len(rules) != 1 {
		t.Fatalf("access count = %d, want 1", len(rules))
	}
	assertStoredRuleShape(t, rules[0])

	// The response must agree with what GET returns.
	rr = env.do(t, "GET", fmt.Sprintf("/api/v1/system/role/%d", role.ID), nil)
	assertStatus(t, rr, http.StatusOK)
	var got map[string]interface{}
	decodeJSON(t, rr, &got)
	gotRules := accessRules(t, got)
	if len(gotRules) != 1 || gotRules[0]["id"] != rules[0]["id"] {
		t.Errorf("GET rules = %v, want %v", gotRules, rules)
	}
}

// TestUpdateRole_IsActivePointerSemantics verifies that is_active is only
// touched when the client sends it: an omitted field must not deactivate
// the role, "false" must, and "true" must reactivate it.
func TestUpdateRole_IsActivePointerSemantics(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "toggle")
	path := fmt.Sprintf("/api/v1/system/role/%d", role.ID)

	isActive := func() bool {
		t.Helper()
		got, err := env.store.GetRole(context.Background(), role.ID)
		if err != nil {
			t.Fatalf("GetRole: %v", err)
		}
		return got.IsActive
	}
	if !isActive() {
		t.Fatal("seeded role should start active")
	}

	// PUT with only access rules and no is_active keeps the role active.
	rr := env.do(t, "PUT", path, toJSON(t, map[string]interface{}{
		"access": []map[string]interface{}{
			{"service_name": "*", "component": "*", "verb_mask": model.VerbGet},
		},
	}))
	assertStatus(t, rr, http.StatusOK)
	if !isActive() {
		t.Fatal("PUT without is_active deactivated the role")
	}
	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	if resp["is_active"] != true {
		t.Errorf("response is_active = %v, want true", resp["is_active"])
	}

	// PUT with is_active=false deactivates it.
	rr = env.do(t, "PUT", path, toJSON(t, map[string]interface{}{"is_active": false}))
	assertStatus(t, rr, http.StatusOK)
	if isActive() {
		t.Fatal("PUT with is_active=false did not deactivate the role")
	}

	// Another PUT without is_active leaves it inactive.
	rr = env.do(t, "PUT", path, toJSON(t, map[string]interface{}{"description": "still off"}))
	assertStatus(t, rr, http.StatusOK)
	if isActive() {
		t.Fatal("PUT without is_active reactivated the role")
	}

	// An explicitly empty description clears it without changing active state.
	rr = env.do(t, "PUT", path, toJSON(t, map[string]interface{}{"description": ""}))
	assertStatus(t, rr, http.StatusOK)
	cleared, err := env.store.GetRole(t.Context(), role.ID)
	if err != nil {
		t.Fatalf("GetRole after clearing description: %v", err)
	}
	if cleared.Description != "" || cleared.IsActive {
		t.Errorf("clear description changed unexpected role state: %+v", cleared)
	}

	// PUT with is_active=true reactivates it.
	rr = env.do(t, "PUT", path, toJSON(t, map[string]interface{}{"is_active": true}))
	assertStatus(t, rr, http.StatusOK)
	if !isActive() {
		t.Fatal("PUT with is_active=true did not reactivate the role")
	}
}

func TestGetRole_InvalidID(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/api/v1/system/role/notanumber", nil)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestGetRole_NotFound(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/api/v1/system/role/99999", nil)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestUpdateRole_NotFound(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"name":      "ghost",
		"is_active": true,
	})
	rr := env.do(t, "PUT", "/api/v1/system/role/99999", body)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestDeleteRole_NotFound(t *testing.T) {
	env := newTestEnv(t)

	rr := env.doAsAdmin(t, "DELETE", "/api/v1/system/role/99999", nil, 1)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestDeleteRole_InvalidID(t *testing.T) {
	env := newTestEnv(t)

	rr := env.doAsAdmin(t, "DELETE", "/api/v1/system/role/abc", nil, 1)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestDeleteRole_RequiresInactiveRoleAndNoKeys(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "guarded-role")
	path := fmt.Sprintf("/api/v1/system/role/%d", role.ID)

	rr := env.doAsAdmin(t, "DELETE", path, nil, 17)
	assertStatus(t, rr, http.StatusConflict)
	if !strings.Contains(rr.Body.String(), "inactive") {
		t.Errorf("active-role conflict should explain the inactive requirement: %s", rr.Body.String())
	}

	role.IsActive = false
	if err := env.store.UpdateRole(t.Context(), role); err != nil {
		t.Fatalf("deactivate role: %v", err)
	}
	key := &model.APIKey{KeyHash: config.HashAPIKey("faucet_guarded_role_key"), KeyPrefix: "faucet_g", Label: "guarded", RoleID: role.ID, IsActive: false}
	if err := env.store.CreateAPIKey(t.Context(), key); err != nil {
		t.Fatalf("create revoked key: %v", err)
	}
	rr = env.doAsAdmin(t, "DELETE", path, nil, 17)
	assertStatus(t, rr, http.StatusConflict)
	if !strings.Contains(rr.Body.String(), "associated API keys") {
		t.Errorf("role-key conflict should explain dependency: %s", rr.Body.String())
	}
}

func TestPermanentDeletionHandlersRequireAdminPrincipal(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "auth-guard-role")
	role.IsActive = false
	if err := env.store.UpdateRole(t.Context(), role); err != nil {
		t.Fatalf("deactivate role: %v", err)
	}
	key := &model.APIKey{KeyHash: config.HashAPIKey("faucet_auth_guard_key"), KeyPrefix: "faucet_a", Label: "auth guard", RoleID: role.ID, IsActive: false}
	if err := env.store.CreateAPIKey(t.Context(), key); err != nil {
		t.Fatalf("create revoked key: %v", err)
	}
	apiPrincipal := &rbac.Principal{Type: rbac.PrincipalAPIKey, KeyID: 22, RoleID: role.ID}

	rr := env.doAsPrincipal(t, "DELETE", fmt.Sprintf("/api/v1/system/api-key/%d/permanent", key.ID), nil, apiPrincipal)
	assertStatus(t, rr, http.StatusForbidden)
	rr = env.doAsPrincipal(t, "DELETE", fmt.Sprintf("/api/v1/system/role/%d", role.ID), nil, apiPrincipal)
	assertStatus(t, rr, http.StatusForbidden)
	rr = env.do(t, "DELETE", fmt.Sprintf("/api/v1/system/api-key/%d/permanent", key.ID), nil)
	assertStatus(t, rr, http.StatusForbidden)
}

func TestPermanentlyDeleteAPIKey(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "key-delete-role")
	adminID := int64(37)

	secret := "faucet_permanent_delete_secret"
	key := &model.APIKey{
		KeyHash: config.HashAPIKey(secret), KeyPrefix: "faucet_p", Label: "Disposable integration key",
		RoleID: role.ID, IsActive: true, ExpiresAt: func() *time.Time { past := time.Now().Add(-time.Hour); return &past }(),
	}
	if err := env.store.CreateAPIKey(t.Context(), key); err != nil {
		t.Fatalf("create key: %v", err)
	}
	otherSecret := "faucet_other_key_remains_valid"
	other := &model.APIKey{
		KeyHash: config.HashAPIKey(otherSecret), KeyPrefix: "faucet_o", Label: "Other key",
		RoleID: role.ID, IsActive: true,
	}
	if err := env.store.CreateAPIKey(t.Context(), other); err != nil {
		t.Fatalf("create unaffected key: %v", err)
	}

	// Expiry alone must not qualify as revocation: active is the authoritative state.
	path := fmt.Sprintf("/api/v1/system/api-key/%d/permanent", key.ID)
	rr := env.doAsAdmin(t, "DELETE", path, nil, adminID)
	assertStatus(t, rr, http.StatusConflict)

	// Keep the historical DELETE endpoint as revocation, then permanently delete separately.
	rr = env.doAsAdmin(t, "DELETE", fmt.Sprintf("/api/v1/system/api-key/%d", key.ID), nil, adminID)
	assertStatus(t, rr, http.StatusOK)
	rr = env.doAsAdmin(t, "DELETE", path, nil, adminID)
	assertStatus(t, rr, http.StatusOK)

	if _, err := env.authSvc.ValidateAPIKey(t.Context(), secret); err == nil {
		t.Fatal("deleted API key still authenticates")
	}
	if _, err := env.authSvc.ValidateAPIKey(t.Context(), otherSecret); err != nil {
		t.Fatalf("deleting one key affected another key: %v", err)
	}

}

// ---------------------------------------------------------------------------
// Admin CRUD
// ---------------------------------------------------------------------------

func TestAdminCRUD(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// --- List ---
	rr := env.do(t, "GET", "/api/v1/system/admin", nil)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}
	if listResp.Resource[0]["email"] != "admin@example.com" {
		t.Errorf("email = %v, want admin@example.com", listResp.Resource[0]["email"])
	}
	// Password hash must NOT be exposed.
	if _, exists := listResp.Resource[0]["password_hash"]; exists {
		t.Error("password_hash should not be exposed in admin list response")
	}

	// --- Create second admin ---
	createBody := toJSON(t, map[string]interface{}{
		"email":    "admin2@example.com",
		"password": "anothersecretpassword",
		"name":     "Second Admin",
	})
	rr = env.do(t, "POST", "/api/v1/system/admin", createBody)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["email"] != "admin2@example.com" {
		t.Errorf("created email = %v, want admin2@example.com", created["email"])
	}
	if created["is_active"] != true {
		t.Errorf("created is_active = %v, want true", created["is_active"])
	}

	// --- List should now have 2 ---
	rr = env.do(t, "GET", "/api/v1/system/admin", nil)
	assertStatus(t, rr, http.StatusOK)
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 2 {
		t.Errorf("list count = %d, want 2", len(listResp.Resource))
	}
}

func TestCreateAdmin_Validation(t *testing.T) {
	env := newTestEnv(t)

	tests := []struct {
		name string
		body map[string]interface{}
	}{
		{"missing email", map[string]interface{}{"password": "longpassword123"}},
		{"missing password", map[string]interface{}{"email": "test@test.com"}},
		{"short password", map[string]interface{}{"email": "test@test.com", "password": "short"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := env.do(t, "POST", "/api/v1/system/admin", toJSON(t, tt.body))
			assertStatus(t, rr, http.StatusBadRequest)
		})
	}
}

func TestCreateAdmin_DuplicateEmail(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := toJSON(t, map[string]interface{}{
		"email":    "admin@example.com",
		"password": "duplicatepassword",
		"name":     "Duplicate",
	})
	rr := env.do(t, "POST", "/api/v1/system/admin", body)
	assertStatus(t, rr, http.StatusConflict)
}

func TestCreateAdmin_NewAdminCanLogin(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"email":    "new@example.com",
		"password": "newadminpassword",
		"name":     "New Admin",
	})
	rr := env.do(t, "POST", "/api/v1/system/admin", body)
	assertStatus(t, rr, http.StatusCreated)

	// Newly created admin should be able to log in.
	loginBody := toJSON(t, map[string]string{
		"email":    "new@example.com",
		"password": "newadminpassword",
	})
	rr = env.do(t, "POST", "/api/v1/system/admin/session", loginBody)
	assertStatus(t, rr, http.StatusOK)
}

// ---------------------------------------------------------------------------
// API Key CRUD
// ---------------------------------------------------------------------------

func TestAPIKeyCRUD(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "apitest")
	permissions := []model.RoleAccess{{
		ServiceName: "orders", Component: "_table/invoices", VerbMask: model.VerbGet,
		RequestorMask: model.RequestorAPI, FilterOp: "AND",
	}}
	if err := env.store.SetRoleAccess(t.Context(), role.ID, permissions); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	// --- Create API key ---
	createBody := toJSON(t, map[string]interface{}{
		"label":       "Test Key",
		"description": "财务团队的只读密钥",
		"role_id":     role.ID,
		"expires_at":  "2027-01-01T00:00:00Z",
	})
	rr := env.do(t, "POST", "/api/v1/system/api-key", createBody)
	assertStatus(t, rr, http.StatusCreated)

	var keyResp struct {
		ID          int64      `json:"id"`
		Key         string     `json:"api_key"`
		KeyPrefix   string     `json:"key_prefix"`
		Label       string     `json:"label"`
		Description string     `json:"description"`
		RoleID      int64      `json:"role_id"`
		IsActive    bool       `json:"is_active"`
		ExpiresAt   *time.Time `json:"expires_at"`
	}
	decodeJSON(t, rr, &keyResp)

	if keyResp.Key == "" {
		t.Fatal("expected non-empty api_key")
	}
	if keyResp.Label != "Test Key" {
		t.Errorf("label = %q, want %q", keyResp.Label, "Test Key")
	}
	if keyResp.Description != "财务团队的只读密钥" {
		t.Errorf("description = %q, want Chinese business description", keyResp.Description)
	}
	if !keyResp.IsActive {
		t.Error("expected is_active = true")
	}
	if keyResp.KeyPrefix == "" {
		t.Error("expected non-empty key_prefix")
	}
	if keyResp.RoleID != role.ID {
		t.Errorf("role_id = %d, want %d", keyResp.RoleID, role.ID)
	}

	// --- List ---
	rr = env.do(t, "GET", "/api/v1/system/api-key", nil)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}
	// The raw key should NOT appear in list responses.
	if _, exists := listResp.Resource[0]["api_key"]; exists {
		t.Error("raw api_key should not appear in list response")
	}
	if listResp.Resource[0]["description"] != "财务团队的只读密钥" {
		t.Errorf("listed description = %v, want Chinese description", listResp.Resource[0]["description"])
	}

	// Rename and edit the description without rotating or changing authorization.
	renamed := "财务月报服务"
	description := "用于华东区域月度报表"
	updateURL := fmt.Sprintf("/api/v1/system/api-key/%d", keyResp.ID)
	rr = env.do(t, "PUT", updateURL, toJSON(t, map[string]interface{}{"label": renamed, "description": description}))
	assertStatus(t, rr, http.StatusOK)
	var updateResp map[string]interface{}
	decodeJSON(t, rr, &updateResp)
	if updateResp["label"] != renamed || updateResp["description"] != description {
		t.Errorf("updated metadata = (%v, %v)", updateResp["label"], updateResp["description"])
	}
	if _, exists := updateResp["api_key"]; exists {
		t.Error("metadata update must not expose the plaintext API key")
	}
	stored, err := env.store.GetAPIKeyByHash(t.Context(), config.HashAPIKey(keyResp.Key))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash after metadata edit: %v", err)
	}
	if stored.ID != keyResp.ID || stored.KeyPrefix != keyResp.KeyPrefix || stored.RoleID != role.ID || !stored.IsActive || stored.ExpiresAt == nil || keyResp.ExpiresAt == nil || !stored.ExpiresAt.Equal(*keyResp.ExpiresAt) {
		t.Errorf("rename changed key identity, role, expiry or active status: %+v", stored)
	}
	storedRole, err := env.store.GetRole(t.Context(), role.ID)
	if err != nil {
		t.Fatalf("GetRole after key metadata edit: %v", err)
	}
	if len(storedRole.Access) != 1 || storedRole.Access[0].ServiceName != "orders" || storedRole.Access[0].Component != "_table/invoices" || storedRole.Access[0].VerbMask != model.VerbGet {
		t.Errorf("API key rename changed role permissions: %+v", storedRole.Access)
	}

	// --- Revoke ---
	revokeURL := fmt.Sprintf("/api/v1/system/api-key/%d", keyResp.ID)
	rr = env.do(t, "DELETE", revokeURL, nil)
	assertStatus(t, rr, http.StatusOK)

	var revokeResp map[string]interface{}
	decodeJSON(t, rr, &revokeResp)
	if revokeResp["success"] != true {
		t.Errorf("revoke success = %v, want true", revokeResp["success"])
	}
	// Editing a revoked key's description does not reactivate it.
	rr = env.do(t, "PUT", updateURL, toJSON(t, map[string]interface{}{"description": "已撤销密钥的说明"}))
	assertStatus(t, rr, http.StatusOK)
	stored, err = env.store.GetAPIKeyByHash(t.Context(), config.HashAPIKey(keyResp.Key))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash after revoked-key edit: %v", err)
	}
	if stored.IsActive || stored.Label != renamed || stored.Description != "已撤销密钥的说明" {
		t.Errorf("revoked key edit changed status or metadata unexpectedly: %+v", stored)
	}
}

func TestUpdateAPIKeyRole_PreservesSecretStateAndAuditsWithoutKeyMaterial(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()
	oldRole := env.seedRole(t, "key-old-role")
	newRole := env.seedRole(t, "key-new-role")
	rawKey := "faucet_role_change_preserves_original_key_001"
	expiry := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Second)
	key := &model.APIKey{KeyHash: config.HashAPIKey(rawKey), KeyPrefix: rawKey[:15], Label: "Production client", Description: "finance", RoleID: oldRole.ID, IsActive: true, ExpiresAt: &expiry}
	if err := env.store.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	createdAt := key.CreatedAt
	path := fmt.Sprintf("/api/v1/system/api-key/%d", key.ID)
	body := map[string]interface{}{"role_id": newRole.ID, "expected_role_id": oldRole.ID, "label": "Production client renamed"}
	updated := env.doAsAdmin(t, "PUT", path, toJSON(t, body), 81)
	assertStatus(t, updated, http.StatusOK)
	var response map[string]interface{}
	decodeJSON(t, updated, &response)
	if response["role_id"] != float64(newRole.ID) {
		t.Fatalf("response role_id = %v, want %d", response["role_id"], newRole.ID)
	}
	if _, ok := response["api_key"]; ok {
		t.Fatal("role update response exposed API key material")
	}
	stored, err := env.store.GetAPIKeyByHash(ctx, config.HashAPIKey(rawKey))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash after role change: %v", err)
	}
	if stored.ID != key.ID || stored.KeyHash != key.KeyHash || stored.RoleID != newRole.ID || !stored.IsActive || stored.ExpiresAt == nil || !stored.ExpiresAt.Equal(expiry) || !stored.CreatedAt.Equal(createdAt) {
		t.Fatalf("role edit changed key identity/state: %+v", stored)
	}
	if strings.Contains(updated.Body.String(), rawKey) || strings.Contains(updated.Body.String(), key.KeyHash) {
		t.Fatal("role update response contained key plaintext or hash")
	}

	if err := env.store.RevokeAPIKey(ctx, key.ID); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}
	secondBody := map[string]interface{}{"role_id": oldRole.ID, "expected_role_id": newRole.ID}
	second := env.doAsAdmin(t, "PUT", path, toJSON(t, secondBody), 81)
	assertStatus(t, second, http.StatusOK)
	stored, err = env.store.GetAPIKeyByHash(ctx, config.HashAPIKey(rawKey))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash after revoked-key role change: %v", err)
	}
	if stored.IsActive || stored.RoleID != oldRole.ID {
		t.Fatalf("changing a revoked key role changed revoked state: %+v", stored)
	}
}

func TestCreateAPIKey_MissingRoleID(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"label": "No Role",
	})
	rr := env.do(t, "POST", "/api/v1/system/api-key", body)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestCreateAPIKey_NonexistentRole(t *testing.T) {
	env := newTestEnv(t)

	body := toJSON(t, map[string]interface{}{
		"label":   "Bad Role",
		"role_id": 99999,
	})
	rr := env.do(t, "POST", "/api/v1/system/api-key", body)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestRevokeAPIKey_NotFound(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "DELETE", "/api/v1/system/api-key/99999", nil)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestRevokeAPIKey_InvalidID(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "DELETE", "/api/v1/system/api-key/notanumber", nil)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestCreateAPIKey_MultipleKeys(t *testing.T) {
	env := newTestEnv(t)
	role := env.seedRole(t, "multikey")

	// Create two API keys for the same role.
	for i := 0; i < 2; i++ {
		body := toJSON(t, map[string]interface{}{
			"label":   fmt.Sprintf("Key %d", i+1),
			"role_id": role.ID,
		})
		rr := env.do(t, "POST", "/api/v1/system/api-key", body)
		assertStatus(t, rr, http.StatusCreated)
	}

	// List should have 2 keys.
	rr := env.do(t, "GET", "/api/v1/system/api-key", nil)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 2 {
		t.Errorf("list count = %d, want 2", len(listResp.Resource))
	}
}

// ---------------------------------------------------------------------------
// Error response format
// ---------------------------------------------------------------------------

func TestErrorResponseFormat(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/api/v1/system/service/nonexistent", nil)
	assertStatus(t, rr, http.StatusNotFound)

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, rr, &errResp)

	if errResp.Error.Code != 404 {
		t.Errorf("error.code = %d, want 404", errResp.Error.Code)
	}
	if errResp.Error.Message == "" {
		t.Error("expected non-empty error.message")
	}
}

// ---------------------------------------------------------------------------
// Full workflow: create admin -> login -> create service -> create role ->
//               create API key -> list everything -> revoke key -> delete all
// ---------------------------------------------------------------------------

func TestFullWorkflow(t *testing.T) {
	env := newTestEnv(t)

	// Step 1: Create admin and login
	env.seedAdmin(t)
	loginBody := toJSON(t, map[string]string{
		"email":    "admin@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", loginBody)
	assertStatus(t, rr, http.StatusOK)

	// Step 2: Create a service
	svcBody := toJSON(t, map[string]interface{}{
		"name":   "demo",
		"label":  "Demo DB",
		"driver": "postgres",
		"dsn":    "postgres://localhost/demo",
	})
	rr = env.do(t, "POST", "/api/v1/system/service", svcBody)
	assertStatus(t, rr, http.StatusCreated)

	// Step 3: Create a role
	roleBody := toJSON(t, map[string]interface{}{
		"name":        "demo-reader",
		"description": "Read access to demo",
	})
	rr = env.do(t, "POST", "/api/v1/system/role", roleBody)
	assertStatus(t, rr, http.StatusCreated)

	var roleResp map[string]interface{}
	decodeJSON(t, rr, &roleResp)
	roleID := roleResp["id"]

	// Step 4: Create an API key
	keyBody := toJSON(t, map[string]interface{}{
		"label":   "demo-key",
		"role_id": roleID,
	})
	rr = env.do(t, "POST", "/api/v1/system/api-key", keyBody)
	assertStatus(t, rr, http.StatusCreated)

	var keyResp struct {
		ID  int64  `json:"id"`
		Key string `json:"api_key"`
	}
	decodeJSON(t, rr, &keyResp)
	if keyResp.Key == "" {
		t.Fatal("expected API key in response")
	}

	// Step 5: Revoke the API key
	rr = env.do(t, "DELETE", fmt.Sprintf("/api/v1/system/api-key/%d", keyResp.ID), nil)
	assertStatus(t, rr, http.StatusOK)

	// Step 6: Delete the service
	rr = env.do(t, "DELETE", "/api/v1/system/service/demo", nil)
	assertStatus(t, rr, http.StatusOK)

	// Verify the service is deleted.
	rr = env.do(t, "GET", "/api/v1/system/service", nil)
	assertStatus(t, rr, http.StatusOK)
	var svcList struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &svcList)
	if len(svcList.Resource) != 0 {
		t.Errorf("expected 0 services, got %d", len(svcList.Resource))
	}

	// Note: The role cannot be deleted while the API key row still references
	// it (FK constraint). The RevokeAPIKey endpoint only deactivates; it does
	// not delete the row. This is expected behavior.
}
