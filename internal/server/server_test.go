package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	mcpClient "github.com/mark3labs/mcp-go/client"
	mcpTransport "github.com/mark3labs/mcp-go/client/transport"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/connector/sqlite"
	"github.com/faucetdb/faucet/internal/knowledge"
	fmcp "github.com/faucetdb/faucet/internal/mcp"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
	"github.com/faucetdb/faucet/internal/service"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

const (
	testJWTSecret = "test-secret-for-jwt-integration-tests"
	testPassword  = "supersecretpassword"
	testAdminName = "Test Admin"
)

// testEnv holds all the shared state for integration tests.
type testEnv struct {
	server   *Server
	store    *config.Store
	authSvc  *service.AuthService
	registry *connector.Registry
}

// newTestEnv creates a fresh test environment with an in-memory config store,
// a default admin account, and a fully wired Server.
func newTestEnv(t *testing.T) *testEnv {
	return newTestEnvWithLogWriter(t, io.Discard)
}

func newTestEnvWithLogWriter(t *testing.T, logWriter io.Writer) *testEnv {
	return newTestEnvWithConfig(t, DefaultConfig(), logWriter)
}

func newTestEnvWithConfig(t *testing.T, cfg Config, logWriter io.Writer) *testEnv {
	t.Helper()

	store, err := config.NewStore("") // in-memory SQLite
	if err != nil {
		t.Fatalf("config.NewStore: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	authSvc := service.NewAuthService(store, testJWTSecret)
	registry := connector.NewRegistry()
	logger := slog.New(slog.NewJSONHandler(logWriter, nil))

	srv := New(cfg, registry, store, authSvc, logger)

	return &testEnv{
		server:   srv,
		store:    store,
		authSvc:  authSvc,
		registry: registry,
	}
}

// seedAdmin creates a default admin account and returns it.
func (e *testEnv) seedAdmin(t *testing.T) *model.Admin {
	t.Helper()
	admin := &model.Admin{
		Email:        "admin@example.com",
		PasswordHash: config.HashAPIKey(testPassword),
		Name:         testAdminName,
		IsActive:     true,
		IsSuperAdmin: true,
	}
	if err := e.store.CreateAdmin(context.Background(), admin); err != nil {
		t.Fatalf("seedAdmin: %v", err)
	}
	return admin
}

// adminToken logs in as the default admin and returns the JWT token string.
func (e *testEnv) adminToken(t *testing.T) string {
	t.Helper()
	body := jsonBody(t, map[string]string{
		"email":    "admin@example.com",
		"password": testPassword,
	})
	rr := e.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusOK)

	var resp struct {
		Token string `json:"session_token"`
	}
	decodeJSON(t, rr, &resp)
	if resp.Token == "" {
		t.Fatal("adminToken: got empty token from login")
	}
	return resp.Token
}

// do executes an HTTP request against the test server and returns the recorder.
// headers is an optional map of header key-value pairs.
func (e *testEnv) do(t *testing.T, method, path string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	e.server.ServeHTTP(rr, req)
	return rr
}

// doAuth executes an authenticated HTTP request using the admin JWT.
func (e *testEnv) doAuth(t *testing.T, method, path string, body io.Reader, token string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, method, path, body, map[string]string{
		"Authorization": "Bearer " + token,
	})
}

// doAPIKey executes an HTTP request authenticated with an API key.
func (e *testEnv) doAPIKey(t *testing.T, method, path string, body io.Reader, apiKey string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, method, path, body, map[string]string{
		"X-API-Key": apiKey,
	})
}

func jsonBody(t *testing.T, v interface{}) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	if err := json.NewEncoder(buf).Encode(v); err != nil {
		t.Fatalf("jsonBody: %v", err)
	}
	return buf
}

func assertStatus(t *testing.T, rr *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rr.Code != want {
		t.Errorf("status = %d, want %d; body = %s", rr.Code, want, rr.Body.String())
	}
}

func assertContentType(t *testing.T, rr *httptest.ResponseRecorder, want string) {
	t.Helper()
	got := rr.Header().Get("Content-Type")
	if got != want {
		t.Errorf("Content-Type = %q, want %q", got, want)
	}
}

func decodeJSON(t *testing.T, rr *httptest.ResponseRecorder, v interface{}) {
	t.Helper()
	if err := json.NewDecoder(rr.Body).Decode(v); err != nil {
		t.Fatalf("decodeJSON: %v; body = %s", err, rr.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Health check tests
// ---------------------------------------------------------------------------

func TestHealthz(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/healthz", nil, nil)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "application/json")

	var resp map[string]string
	decodeJSON(t, rr, &resp)
	if resp["status"] != "ok" {
		t.Errorf("status = %q, want %q", resp["status"], "ok")
	}
}

func TestReadyz(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/readyz", nil, nil)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "application/json")

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	if resp["status"] != "ok" {
		t.Errorf("status = %q, want %q", resp["status"], "ok")
	}
	// With no active connectors, checks should be an empty map.
	checks, ok := resp["checks"].(map[string]interface{})
	if !ok {
		t.Fatal("expected checks to be a map")
	}
	if len(checks) != 0 {
		t.Errorf("expected 0 checks with no connectors, got %d", len(checks))
	}
}

// ---------------------------------------------------------------------------
// Admin login/logout tests
// ---------------------------------------------------------------------------

func TestAdminLogin_Success(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := jsonBody(t, map[string]string{
		"email":    "admin@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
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
	if resp.Name != testAdminName {
		t.Errorf("name = %q, want %q", resp.Name, testAdminName)
	}
}

func TestAdminLogin_WrongPassword(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := jsonBody(t, map[string]string{
		"email":    "admin@example.com",
		"password": "wrongpassword",
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestAdminLogin_UnknownEmail(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	body := jsonBody(t, map[string]string{
		"email":    "nobody@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestAdminLogin_MissingFields(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Missing password
	body := jsonBody(t, map[string]string{"email": "admin@example.com"})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusBadRequest)

	// Missing email
	body = jsonBody(t, map[string]string{"password": testPassword})
	rr = env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestAdminLogin_InactiveAccount(t *testing.T) {
	env := newTestEnv(t)
	admin := &model.Admin{
		Email:        "inactive@example.com",
		PasswordHash: config.HashAPIKey(testPassword),
		Name:         "Inactive Admin",
		IsActive:     false,
	}
	if err := env.store.CreateAdmin(context.Background(), admin); err != nil {
		t.Fatalf("CreateAdmin: %v", err)
	}

	body := jsonBody(t, map[string]string{
		"email":    "inactive@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestAdminLogout(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "DELETE", "/api/v1/system/admin/session", nil, nil)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)
	if resp["success"] != true {
		t.Errorf("success = %v, want true", resp["success"])
	}
}

// ---------------------------------------------------------------------------
// Authentication / authorization tests
// ---------------------------------------------------------------------------

func TestSystemEndpoints_Unauthenticated(t *testing.T) {
	env := newTestEnv(t)

	// All system admin endpoints (other than login/logout) should reject
	// unauthenticated requests with 401.
	endpoints := []struct {
		method string
		path   string
	}{
		{"GET", "/api/v1/system/service"},
		{"POST", "/api/v1/system/service"},
		{"POST", "/api/v1/system/service/discover-databases"},
		{"GET", "/api/v1/system/role"},
		{"POST", "/api/v1/system/role"},
		{"GET", "/api/v1/system/admin"},
		{"POST", "/api/v1/system/admin"},
		{"GET", "/api/v1/system/api-key"},
		{"POST", "/api/v1/system/api-key"},
		{"PUT", "/api/v1/system/api-key/1"},
	}

	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			var body io.Reader
			if ep.method == "POST" {
				body = jsonBody(t, map[string]string{})
			}
			rr := env.do(t, ep.method, ep.path, body, nil)
			assertStatus(t, rr, http.StatusUnauthorized)
		})
	}
}

func TestSystemEndpoints_InvalidJWT(t *testing.T) {
	env := newTestEnv(t)

	rr := env.doAuth(t, "GET", "/api/v1/system/service", nil, "invalid.jwt.token")
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestSystemEndpoints_ExpiredJWT(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Issue a token that already expired.
	token, err := env.authSvc.IssueJWT(context.Background(), 1, "admin@example.com", -1*time.Hour)
	if err != nil {
		t.Fatalf("IssueJWT: %v", err)
	}

	rr := env.doAuth(t, "GET", "/api/v1/system/service", nil, token)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestSystemEndpoints_APIKeyNotAdmin(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Create a role and API key.
	role := &model.Role{Name: "reader", IsActive: true}
	if err := env.store.CreateRole(context.Background(), role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	rawKey := "faucet_testapikey1234567890abcdef"
	keyHash := config.HashAPIKey(rawKey)
	apiKey := &model.APIKey{
		KeyHash:   keyHash,
		KeyPrefix: rawKey[:15],
		Label:     "test",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(context.Background(), apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// API keys are not admin, so system endpoints should return 403.
	rr := env.doAPIKey(t, "GET", "/api/v1/system/service", nil, rawKey)
	assertStatus(t, rr, http.StatusForbidden)
	rr = env.doAPIKey(t, "POST", "/api/v1/system/service/discover-databases", jsonBody(t, map[string]interface{}{"driver": "mssql"}), rawKey)
	assertStatus(t, rr, http.StatusForbidden)
	rr = env.doAPIKey(t, "PUT", "/api/v1/system/api-key/1", jsonBody(t, map[string]interface{}{"label": "attacker"}), rawKey)
	assertStatus(t, rr, http.StatusForbidden)
}

func TestKnowledgeManagementRBACAndReviewIsServerOwned(t *testing.T) {
	env := newTestEnv(t)
	admin := env.seedAdmin(t)
	token := env.adminToken(t)
	ctx := context.Background()
	serviceConfig := &model.ServiceConfig{Name: "knowledge-test", Driver: "sqlite", DSN: ":memory:", IsActive: true}
	if err := env.store.CreateService(ctx, serviceConfig); err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "ReadALL", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{
		{ServiceName: serviceConfig.Name, Component: "_table/*", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI},
		{ServiceName: serviceConfig.Name, Component: "_schema/*", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI},
		{ServiceName: serviceConfig.Name, Component: "_knowledge", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI},
		{ServiceName: serviceConfig.Name, Component: "_knowledge/*", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI},
	}); err != nil {
		t.Fatal(err)
	}
	apiKey := "faucet_knowledge_test_key_123456789"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(apiKey), KeyPrefix: apiKey[:15], Label: "knowledge test", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/system/knowledge/service/knowledge-test"
	assertStatus(t, env.doAPIKey(t, "GET", path+"/items", nil, apiKey), http.StatusOK)

	makeItem := func(key, title string) map[string]any {
		return map[string]any{
			"key": key, "kind": "A", "locale": "zh-CN", "title": title, "description": "数据源用途说明",
			"targets": []any{}, "sensitivity": "internal", "source": map[string]any{"type": "manual"},
			"payload_schema_version": "1.0.0",
			"payload":                map[string]any{"system_name": "Knowledge test", "chinese_name": "知识测试", "purpose": "审核流程", "scope": "测试数据源", "naming_rules": []any{}, "query_cautions": []any{}},
		}
	}
	assertStatus(t, env.doAPIKey(t, "POST", path+"/items", jsonBody(t, map[string]any{"item": makeItem("unauthorized-create", "未授权新增")}), apiKey), http.StatusForbidden)
	assertStatus(t, env.doAPIKey(t, "POST", path+"/imports/validate", jsonBody(t, map[string]any{"file": map[string]any{}}), apiKey), http.StatusForbidden)
	assertStatus(t, env.doAPIKey(t, "GET", path+"/export", nil, apiKey), http.StatusForbidden)
	assertStatus(t, env.doAPIKey(t, "GET", path+"/audit", nil, apiKey), http.StatusForbidden)
	assertStatus(t, env.doAPIKey(t, "POST", path+"/review/preview", jsonBody(t, map[string]any{"action": "approve", "ids": []int64{1}}), apiKey), http.StatusForbidden)
	items := []any{makeItem("invoice-term", "发票业务术语"), makeItem("staff-term", "员工业务术语")}
	file := map[string]any{
		"format": "faucet.business-knowledge", "schema_version": "1.0.0", "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
		"service": map[string]any{"name": serviceConfig.Name, "driver": serviceConfig.Driver, "schema_name": serviceConfig.Schema}, "items": items,
	}
	spoof := map[string]any{}
	for key, value := range file {
		spoof[key] = value
	}
	spoofItems := []any{makeItem("spoofed-review", "伪造审核状态")}
	spoofItems[0].(map[string]any)["reviewer_admin_id"] = admin.ID
	spoof["items"] = spoofItems
	spoofBytes, _ := json.Marshal(spoof)
	assertStatus(t, env.doAuth(t, "POST", path+"/imports/validate", bytes.NewReader(spoofBytes), token), http.StatusUnprocessableEntity)

	fileBytes, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}
	preview := env.doAuth(t, "POST", path+"/imports/validate", bytes.NewReader(fileBytes), token)
	assertStatus(t, preview, http.StatusOK)
	var importResult struct {
		PlanToken  string `json:"plan_token"`
		FileSHA256 string `json:"file_sha256"`
	}
	decodeJSON(t, preview, &importResult)
	if importResult.PlanToken == "" || importResult.FileSHA256 == "" {
		t.Fatal("import preview did not return a plan token and digest")
	}
	apply := env.doAuth(t, "POST", path+"/imports", jsonBody(t, map[string]any{"plan_token": importResult.PlanToken, "file_sha256": importResult.FileSHA256, "approve": true}), token)
	assertStatus(t, apply, http.StatusOK)
	for _, key := range []string{"invoice-term", "staff-term"} {
		record, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, key, "zh-CN")
		if err != nil {
			t.Fatal(err)
		}
		if record.ReviewStatus != "verified" || record.ReviewerAdminID == nil || *record.ReviewerAdminID != admin.ID || record.ReviewedAt == nil {
			t.Fatalf("import approval metadata was not server-generated for %s: %+v", key, record)
		}
	}
	duplicateFile := map[string]any{
		"format": "faucet.business-knowledge", "schema_version": "1.0.0", "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
		"service": map[string]any{"name": serviceConfig.Name, "driver": serviceConfig.Driver, "schema_name": serviceConfig.Schema},
		"items":   []any{makeItem("invoice-term-copy", "发票业务术语")},
	}
	duplicateBytes, err := json.Marshal(duplicateFile)
	if err != nil {
		t.Fatal(err)
	}
	duplicatePreview := env.doAuth(t, "POST", path+"/imports/validate", bytes.NewReader(duplicateBytes), token)
	assertStatus(t, duplicatePreview, http.StatusOK)
	var duplicateResult struct {
		Items []struct {
			Key                 string `json:"key"`
			DuplicateCandidates []struct {
				ID  int64  `json:"id"`
				Key string `json:"key"`
			} `json:"duplicate_candidates"`
		} `json:"items"`
	}
	decodeJSON(t, duplicatePreview, &duplicateResult)
	if len(duplicateResult.Items) != 1 || duplicateResult.Items[0].Key != "invoice-term-copy" || len(duplicateResult.Items[0].DuplicateCandidates) != 1 || duplicateResult.Items[0].DuplicateCandidates[0].Key != "invoice-term" || duplicateResult.Items[0].DuplicateCandidates[0].ID <= 0 {
		t.Fatalf("key-independent duplicate candidate missing from preview: %+v", duplicateResult.Items)
	}
	var review struct {
		PlanToken string `json:"plan_token"`
		Count     int    `json:"count"`
	}
	preview = env.doAuth(t, "POST", path+"/review/preview", jsonBody(t, map[string]any{"action": "revoke", "q": "发票"}), token)
	assertStatus(t, preview, http.StatusOK)
	decodeJSON(t, preview, &review)
	if review.Count != 1 {
		t.Fatalf("query-scoped review selected %d records, want 1", review.Count)
	}
	assertStatus(t, env.doAuth(t, "POST", path+"/review", jsonBody(t, map[string]any{"plan_token": review.PlanToken}), token), http.StatusOK)
	revoked, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, "invoice-term", "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if revoked.ReviewStatus != "revoked" || revoked.ReviewerAdminID == nil || *revoked.ReviewerAdminID != admin.ID || revoked.ReviewedAt == nil {
		t.Fatalf("revocation actor/time were not server-generated: %+v", revoked)
	}
	untouched, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, "staff-term", "zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if untouched.ReviewStatus != "verified" {
		t.Fatalf("query scope changed an unrelated record: %s", untouched.ReviewStatus)
	}
}

func TestKnowledgeAPIKeyMaintenanceRESTWorkflow(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	serviceConfig := &model.ServiceConfig{Name: "knowledge-api-test", Driver: "sqlite", DSN: ":memory:", IsActive: true}
	if err := env.store.CreateService(ctx, serviceConfig); err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "Knowledge Editor", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	capability := func(id string) model.RoleAccess {
		return model.RoleAccess{ServiceName: serviceConfig.Name, Component: "_knowledge/*", PermissionID: id, RequestorMask: model.RequestorAPI}
	}
	rules := []model.RoleAccess{capability("knowledge.key_namespace"), capability("knowledge.create"), capability("knowledge.update"), capability("knowledge.import"), capability("knowledge.read_unpublished")}
	if err := env.store.SetRoleAccess(ctx, role.ID, rules); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_knowledge_rest_api_workflow_key_123"
	apiKey := &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "knowledge REST workflow", RoleID: role.ID, IsActive: true}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/system/knowledge/service/" + serviceConfig.Name
	makeItem := func(key, title, description string) map[string]any {
		return map[string]any{
			"key": key, "kind": "A", "locale": "zh-CN", "title": title, "description": description,
			"targets": []any{}, "sensitivity": "internal", "source": map[string]any{"type": "manual"},
			"payload_schema_version": "1.0.0",
			"payload":                map[string]any{"system_name": "Synthetic", "chinese_name": "合成测试", "purpose": "REST workflow", "scope": "Test only", "naming_rules": []any{}, "query_cautions": []any{}},
		}
	}
	createdResponse := env.doAPIKey(t, http.MethodPost, path+"/items", jsonBody(t, map[string]any{"item": makeItem("rest-term", "REST 知识", "初始说明")}), secret)
	assertStatus(t, createdResponse, http.StatusCreated)
	var created struct {
		ID           int64  `json:"id"`
		Revision     int64  `json:"revision"`
		ReviewStatus string `json:"review_status"`
		ReviewerType string `json:"reviewer_type"`
	}
	decodeJSON(t, createdResponse, &created)
	if created.ID <= 0 || created.Revision != 1 || created.ReviewStatus != "needs_review" || created.ReviewerType != "" {
		t.Fatalf("new API knowledge item has unexpected lifecycle/reviewer fields: %+v", created)
	}
	assertStatus(t, env.doAPIKey(t, http.MethodPost, path+"/review/preview", jsonBody(t, map[string]any{"action": "approve", "ids": []int64{created.ID}}), secret), http.StatusForbidden)
	assertStatus(t, env.doAPIKey(t, http.MethodGet, path+"/export", nil, secret), http.StatusForbidden)
	listed := env.doAPIKey(t, http.MethodGet, path+"/items?review_status=needs_review", nil, secret)
	assertStatus(t, listed, http.StatusOK)
	var listResult struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
	}
	decodeJSON(t, listed, &listResult)
	if listResult.Total != 1 || len(listResult.Items) != 1 || listResult.Items[0].ID != created.ID {
		t.Fatalf("Editor could not read authorized unpublished knowledge: %+v", listResult)
	}

	updatedItem := makeItem("rest-term", "REST 知识", "修订后的说明")
	updatedResponse := env.doAPIKey(t, http.MethodPut, path+fmt.Sprintf("/items/%d", created.ID), jsonBody(t, map[string]any{"item": updatedItem, "revision": created.Revision}), secret)
	assertStatus(t, updatedResponse, http.StatusOK)
	var updated struct {
		Revision int64 `json:"revision"`
	}
	decodeJSON(t, updatedResponse, &updated)
	if updated.Revision != created.Revision+1 {
		t.Fatalf("update revision = %d, want %d", updated.Revision, created.Revision+1)
	}
	staleUpdate := env.doAPIKey(t, http.MethodPut, path+fmt.Sprintf("/items/%d", created.ID), jsonBody(t, map[string]any{"item": makeItem("rest-term", "stale update probe", "must not be applied"), "revision": created.Revision}), secret)
	assertStatus(t, staleUpdate, http.StatusConflict)
	stillUpdated, err := env.store.GetKnowledge(ctx, serviceConfig.ID, created.ID)
	if err != nil || stillUpdated.Title != "REST 知识" || stillUpdated.Revision != updated.Revision {
		t.Fatalf("stale revision update changed the item: record=%+v err=%v", stillUpdated, err)
	}

	importFile := map[string]any{
		"format": "faucet.business-knowledge", "schema_version": "1.0.0", "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
		"service": map[string]any{"name": serviceConfig.Name, "driver": serviceConfig.Driver, "schema_name": serviceConfig.Schema},
		"items":   []any{makeItem("import-term", "导入知识", "批量导入说明")},
	}
	validated := env.doAPIKey(t, http.MethodPost, path+"/imports/validate", jsonBody(t, importFile), secret)
	assertStatus(t, validated, http.StatusOK)
	var plan struct {
		PlanToken  string `json:"plan_token"`
		FileSHA256 string `json:"file_sha256"`
	}
	decodeJSON(t, validated, &plan)
	if plan.PlanToken == "" || plan.FileSHA256 == "" {
		t.Fatal("API Key import preview omitted its plan token or file digest")
	}
	applied := env.doAPIKey(t, http.MethodPost, path+"/imports", jsonBody(t, map[string]any{"plan_token": plan.PlanToken, "file_sha256": plan.FileSHA256}), secret)
	assertStatus(t, applied, http.StatusOK)
	imported, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, "import-term", "zh-CN")
	if err != nil || imported.ReviewStatus != "needs_review" {
		t.Fatalf("Editor import did not stay unpublished: record=%+v err=%v", imported, err)
	}
	secondListPage := env.doAPIKey(t, http.MethodGet, path+"/items?review_status=needs_review&limit=1&offset=1", nil, secret)
	assertStatus(t, secondListPage, http.StatusOK)
	var pageResult struct {
		Items   []json.RawMessage `json:"items"`
		Total   int               `json:"total"`
		Offset  int               `json:"offset"`
		HasMore bool              `json:"has_more"`
	}
	decodeJSON(t, secondListPage, &pageResult)
	if len(pageResult.Items) != 1 || pageResult.Total != 2 || pageResult.Offset != 1 || pageResult.HasMore {
		t.Fatalf("knowledge list pagination returned incorrect authorized metadata: %+v", pageResult)
	}

	rules = append(rules,
		capability("knowledge.publish"), capability("knowledge.revoke"), capability("knowledge.delete"),
		capability("knowledge.export"), capability("knowledge.audit"),
		model.RoleAccess{ServiceName: serviceConfig.Name, Component: "_knowledge", VerbMask: model.VerbGet, RequestorMask: model.RequestorAPI},
	)
	if err := env.store.SetRoleAccess(ctx, role.ID, rules); err != nil {
		t.Fatal(err)
	}
	var review struct {
		PlanToken string `json:"plan_token"`
	}
	preview := env.doAPIKey(t, http.MethodPost, path+"/review/preview", jsonBody(t, map[string]any{"action": "approve", "ids": []int64{created.ID}}), secret)
	assertStatus(t, preview, http.StatusOK)
	decodeJSON(t, preview, &review)
	assertStatus(t, env.doAPIKey(t, http.MethodPost, path+"/review", jsonBody(t, map[string]any{"plan_token": review.PlanToken}), secret), http.StatusOK)
	verified, err := env.store.GetKnowledge(ctx, serviceConfig.ID, created.ID)
	if err != nil || verified.ReviewStatus != "verified" || verified.ReviewerType != "api_key" || verified.ReviewerAPIKeyID == nil || *verified.ReviewerAPIKeyID != apiKey.ID {
		t.Fatalf("API Key review metadata was not server-recorded: record=%+v err=%v", verified, err)
	}
	staleDelete := env.doAPIKey(t, http.MethodDelete, path+fmt.Sprintf("/items/%d?revision=%d", created.ID, verified.Revision+1), nil, secret)
	assertStatus(t, staleDelete, http.StatusConflict)
	stillVerified, err := env.store.GetKnowledge(ctx, serviceConfig.ID, created.ID)
	if err != nil || stillVerified.State == "retired" || stillVerified.Revision != verified.Revision {
		t.Fatalf("stale revision delete changed the item: record=%+v err=%v", stillVerified, err)
	}

	firstPage := env.doAPIKey(t, http.MethodGet, path+"/export?limit=1&offset=0", nil, secret)
	assertStatus(t, firstPage, http.StatusOK)
	if firstPage.Header().Get("X-Faucet-Knowledge-Has-More") != "true" {
		t.Fatalf("first authorized export page should advertise another page, got headers %v", firstPage.Header())
	}
	var exportFile struct {
		Items []json.RawMessage `json:"items"`
	}
	decodeJSON(t, firstPage, &exportFile)
	if len(exportFile.Items) != 1 {
		t.Fatalf("export page returned %d items, want 1", len(exportFile.Items))
	}
	secondPage := env.doAPIKey(t, http.MethodGet, path+"/export?limit=1&offset=1", nil, secret)
	assertStatus(t, secondPage, http.StatusOK)
	if secondPage.Header().Get("X-Faucet-Knowledge-Has-More") != "false" {
		t.Fatalf("second authorized export page should be final, got headers %v", secondPage.Header())
	}
	decodeJSON(t, secondPage, &exportFile)
	if len(exportFile.Items) != 1 {
		t.Fatalf("second export page returned %d items, want 1", len(exportFile.Items))
	}

	audit := env.doAPIKey(t, http.MethodGet, path+"/audit?limit=100", nil, secret)
	assertStatus(t, audit, http.StatusOK)
	var auditResult struct {
		Items []struct {
			ActorType     string `json:"actor_type"`
			ActorAPIKeyID *int64 `json:"actor_api_key_id"`
		} `json:"items"`
	}
	decodeJSON(t, audit, &auditResult)
	if len(auditResult.Items) < 4 {
		t.Fatalf("audit response omitted knowledge write/review history: %+v", auditResult.Items)
	}
	for _, entry := range auditResult.Items {
		if entry.ActorType != "api_key" || entry.ActorAPIKeyID == nil || *entry.ActorAPIKeyID != apiKey.ID {
			t.Fatalf("knowledge audit entry lost its API Key actor snapshot: %+v", entry)
		}
	}

	preview = env.doAPIKey(t, http.MethodPost, path+"/review/preview", jsonBody(t, map[string]any{"action": "revoke", "ids": []int64{created.ID}}), secret)
	assertStatus(t, preview, http.StatusOK)
	decodeJSON(t, preview, &review)
	assertStatus(t, env.doAPIKey(t, http.MethodPost, path+"/review", jsonBody(t, map[string]any{"plan_token": review.PlanToken}), secret), http.StatusOK)
	assertStatus(t, env.doAPIKey(t, http.MethodDelete, path+fmt.Sprintf("/items/%d?revision=%d", imported.ID, imported.Revision), nil, secret), http.StatusOK)
	retired, err := env.store.GetKnowledge(ctx, serviceConfig.ID, imported.ID)
	if err != nil || retired.State != "retired" {
		t.Fatalf("API Key delete did not retire the knowledge item: record=%+v err=%v", retired, err)
	}
}

func TestKnowledgeKeyNamespacePermissionPreventsNaturalKeyConflictOracle(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	serviceConfig := &model.ServiceConfig{Name: "knowledge-key-scope-test", Driver: "sqlite", DSN: ":memory:", IsActive: true}
	if err := env.store.CreateService(ctx, serviceConfig); err != nil {
		t.Fatal(err)
	}
	admin := env.seedAdmin(t)
	role := &model.Role{Name: "Scoped knowledge writer", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	capability := func(id string) model.RoleAccess {
		return model.RoleAccess{ServiceName: serviceConfig.Name, Component: "_knowledge/*", PermissionID: id, RequestorMask: model.RequestorAPI}
	}
	writeRules := []model.RoleAccess{capability("knowledge.create"), capability("knowledge.update"), capability("knowledge.import")}
	if err := env.store.SetRoleAccess(ctx, role.ID, writeRules); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_knowledge_key_namespace_probe_123456"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "key namespace probe", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	makeItem := func(key, title string) knowledge.ExchangeItem {
		return knowledge.ExchangeItem{
			Key: key, Kind: "A", Locale: "en-US", Title: title, Description: "Synthetic natural-key authorization test",
			Targets: []knowledge.Target{}, Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: "1.0.0",
			Payload: map[string]any{"system_name": "Synthetic", "chinese_name": "合成测试", "purpose": "Natural-key authorization", "scope": "Test only", "naming_rules": []any{}, "query_cautions": []any{}},
		}
	}
	for _, key := range []string{"existing-key", "update-target"} {
		if _, err := env.store.CreateKnowledge(ctx, serviceConfig.ID, makeItem(key, key), map[int]string{}, admin.ID, false, "", "current"); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/system/knowledge/service/" + serviceConfig.Name
	toBody := func(item knowledge.ExchangeItem) map[string]any { return map[string]any{"item": item} }
	createExisting := env.doAPIKey(t, http.MethodPost, path+"/items", jsonBody(t, toBody(makeItem("existing-key", "collision"))), secret)
	createMissing := env.doAPIKey(t, http.MethodPost, path+"/items", jsonBody(t, toBody(makeItem("never-seen-key", "new"))), secret)
	assertStatus(t, createExisting, http.StatusForbidden)
	assertStatus(t, createMissing, http.StatusForbidden)
	if createExisting.Body.String() != createMissing.Body.String() {
		t.Fatalf("unauthorized create disclosed natural-key existence: existing=%q missing=%q", createExisting.Body.String(), createMissing.Body.String())
	}

	var updateTarget struct{ ID, Revision int64 }
	seeded, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, "update-target", "en-US")
	if err != nil {
		t.Fatal(err)
	}
	updateTarget.ID, updateTarget.Revision = seeded.ID, seeded.Revision
	updateExisting := env.doAPIKey(t, http.MethodPut, path+fmt.Sprintf("/items/%d", updateTarget.ID), jsonBody(t, map[string]any{"item": makeItem("existing-key", "collision"), "revision": updateTarget.Revision}), secret)
	updateMissing := env.doAPIKey(t, http.MethodPut, path+fmt.Sprintf("/items/%d", updateTarget.ID), jsonBody(t, map[string]any{"item": makeItem("never-seen-key", "new"), "revision": updateTarget.Revision}), secret)
	assertStatus(t, updateExisting, http.StatusForbidden)
	assertStatus(t, updateMissing, http.StatusForbidden)
	if updateExisting.Body.String() != updateMissing.Body.String() {
		t.Fatalf("unauthorized update disclosed natural-key existence: existing=%q missing=%q", updateExisting.Body.String(), updateMissing.Body.String())
	}

	makeFile := func(key string) map[string]any {
		item := makeItem(key, key)
		return map[string]any{
			"format": knowledge.Format, "schema_version": knowledge.SchemaVersion, "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
			"service": map[string]any{"name": serviceConfig.Name, "driver": serviceConfig.Driver, "schema_name": serviceConfig.Schema}, "items": []any{item},
		}
	}
	importExisting := env.doAPIKey(t, http.MethodPost, path+"/imports/validate", jsonBody(t, makeFile("existing-key")), secret)
	importMissing := env.doAPIKey(t, http.MethodPost, path+"/imports/validate", jsonBody(t, makeFile("never-seen-key")), secret)
	assertStatus(t, importExisting, http.StatusForbidden)
	assertStatus(t, importMissing, http.StatusForbidden)
	if importExisting.Body.String() != importMissing.Body.String() {
		t.Fatalf("unauthorized import preview disclosed natural-key existence: existing=%q missing=%q", importExisting.Body.String(), importMissing.Body.String())
	}

	writeRules = append(writeRules, capability(rbac.KnowledgeKeyNamespacePermissionID))
	if err := env.store.SetRoleAccess(ctx, role.ID, writeRules); err != nil {
		t.Fatal(err)
	}
	assertStatus(t, env.doAPIKey(t, http.MethodPost, path+"/items", jsonBody(t, toBody(makeItem("existing-key", "collision"))), secret), http.StatusConflict)
	assertStatus(t, env.doAPIKey(t, http.MethodPut, path+fmt.Sprintf("/items/%d", updateTarget.ID), jsonBody(t, map[string]any{"item": makeItem("existing-key", "collision"), "revision": updateTarget.Revision}), secret), http.StatusConflict)

	preview := env.doAPIKey(t, http.MethodPost, path+"/imports/validate", jsonBody(t, makeFile("apply-after-revoke")), secret)
	assertStatus(t, preview, http.StatusOK)
	var plan struct{ PlanToken, FileSHA256 string }
	decodeJSON(t, preview, &plan)
	writeRules = writeRules[:len(writeRules)-1]
	if err := env.store.SetRoleAccess(ctx, role.ID, writeRules); err != nil {
		t.Fatal(err)
	}
	applied := env.doAPIKey(t, http.MethodPost, path+"/imports", jsonBody(t, map[string]any{"plan_token": plan.PlanToken, "file_sha256": plan.FileSHA256}), secret)
	assertStatus(t, applied, http.StatusForbidden)
	if _, err := env.store.GetKnowledgeByKey(ctx, serviceConfig.ID, "apply-after-revoke", "en-US"); err == nil {
		t.Fatal("import applied after the key-namespace permission was revoked")
	}
}

func TestKnowledgeRetargetDoesNotEnumerateUnauthorizedSchemaObjects(t *testing.T) {
	env, _ := newTestEnvWithSQLite(t)
	ctx := context.Background()
	serviceConfig, err := env.store.GetServiceByName(ctx, "testdb")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := env.store.GetAdminByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "Scoped retarget writer", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	access := []model.RoleAccess{
		{ServiceName: serviceConfig.Name, Component: "_knowledge/old_table", VerbMask: 0, PermissionID: "knowledge.update", RequestorMask: model.RequestorAPI},
		{ServiceName: serviceConfig.Name, Component: "_knowledge/*", VerbMask: 0, PermissionID: rbac.KnowledgeKeyNamespacePermissionID, RequestorMask: model.RequestorAPI},
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, access); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_retarget_schema_oracle_key_123456"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "retarget schema probe", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	item := knowledge.ExchangeItem{
		Key: "retarget-schema-probe", Kind: "B", Locale: "en-US", Title: "Target probe", Description: "Synthetic authorization test",
		Targets:     []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "old_table", Role: "primary"}},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: "1.0.0",
		Payload: map[string]any{"object_type": "table", "chinese_name": "合成测试", "purpose": "Schema authorization", "grain": "one row", "category": "master", "common_filters": []any{}, "recommendation": "normal"},
	}
	created, err := env.store.CreateKnowledge(ctx, serviceConfig.ID, item, map[int]string{0: ""}, admin.ID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/system/knowledge/service/%s/items/%d/targets", serviceConfig.Name, created.ID)
	retarget := func(object string) *httptest.ResponseRecorder {
		return env.doAPIKey(t, http.MethodPatch, path, jsonBody(t, map[string]any{
			"revision": created.Revision,
			"targets":  []any{map[string]any{"schema_name": "main", "object_type": "table", "object_name": object, "role": "primary"}},
		}), secret)
	}
	existingUnauthorized := retarget("users")
	missingUnauthorized := retarget("object_that_does_not_exist")
	assertStatus(t, existingUnauthorized, http.StatusForbidden)
	assertStatus(t, missingUnauthorized, http.StatusForbidden)
	if existingUnauthorized.Body.String() != missingUnauthorized.Body.String() {
		t.Fatalf("retarget disclosed unauthorized schema object existence: existing=%q missing=%q", existingUnauthorized.Body.String(), missingUnauthorized.Body.String())
	}
}

func TestKnowledgeDeleteHidesRevisionConflictForInaccessibleItems(t *testing.T) {
	env, _ := newTestEnvWithSQLite(t)
	ctx := context.Background()
	serviceConfig, err := env.store.GetServiceByName(ctx, "testdb")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := env.store.GetAdminByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "Scoped delete role", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{{ServiceName: serviceConfig.Name, Component: "_knowledge/visible_table", VerbMask: 0, PermissionID: "knowledge.delete", RequestorMask: model.RequestorAPI}}); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_delete_revision_oracle_key_123456"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "delete revision probe", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	hidden := knowledge.ExchangeItem{
		Key: "hidden-delete-probe", Kind: "B", Locale: "en-US", Title: "Hidden delete target", Description: "Synthetic authorization test",
		Targets:     []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "secret_table", Role: "primary"}},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: "1.0.0",
		Payload: map[string]any{"object_type": "table", "chinese_name": "合成测试", "purpose": "Delete authorization", "grain": "one row", "category": "master", "common_filters": []any{}, "recommendation": "normal"},
	}
	created, err := env.store.CreateKnowledge(ctx, serviceConfig.ID, hidden, map[int]string{0: ""}, admin.ID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/v1/system/knowledge/service/%s/items/%%d?revision=2", serviceConfig.Name)
	inaccessible := env.doAPIKey(t, http.MethodDelete, fmt.Sprintf(path, created.ID), nil, secret)
	missing := env.doAPIKey(t, http.MethodDelete, fmt.Sprintf(path, created.ID+1000), nil, secret)
	assertStatus(t, inaccessible, http.StatusNotFound)
	assertStatus(t, missing, http.StatusNotFound)
	if inaccessible.Body.String() != missing.Body.String() {
		t.Fatalf("delete disclosed revision conflict for an inaccessible item: hidden=%q missing=%q", inaccessible.Body.String(), missing.Body.String())
	}
}

func TestKnowledgeImportPreviewDoesNotEnumerateUnauthorizedSchemaObjects(t *testing.T) {
	env, _ := newTestEnvWithSQLite(t)
	ctx := context.Background()
	role := &model.Role{Name: "Scoped Knowledge Importer", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{{ServiceName: "testdb", Component: "_knowledge/allowed_table", PermissionID: "knowledge.import", RequestorMask: model.RequestorAPI}}); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_knowledge_schema_scope_key_123456"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "schema scope test", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}

	makeImport := func(key, object string) map[string]any {
		item := map[string]any{
			"key": key, "kind": "B", "locale": "en-US", "title": "Scope test", "description": "Synthetic schema authorization test",
			"targets":     []any{map[string]any{"schema_name": "main", "object_type": "table", "object_name": object, "role": "primary"}},
			"sensitivity": "internal", "source": map[string]any{"type": "manual"}, "payload_schema_version": "1.0.0",
			"payload": map[string]any{"object_type": "table", "chinese_name": "合成测试", "purpose": "schema authorization", "grain": "one row", "category": "master", "common_filters": []any{}, "recommendation": "normal"},
		}
		return map[string]any{
			"format": "faucet.business-knowledge", "schema_version": "1.0.0", "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
			"service": map[string]any{"name": "testdb", "driver": "sqlite", "schema_name": ""}, "items": []any{item},
		}
	}
	path := "/api/v1/system/knowledge/service/testdb/imports/validate"
	unauthorizedExisting := env.doAPIKey(t, http.MethodPost, path, jsonBody(t, makeImport("existing-object-probe", "users")), secret)
	unauthorizedMissing := env.doAPIKey(t, http.MethodPost, path, jsonBody(t, makeImport("missing-object-probe", "object_that_does_not_exist")), secret)
	assertStatus(t, unauthorizedExisting, http.StatusForbidden)
	assertStatus(t, unauthorizedMissing, http.StatusForbidden)
	if strings.TrimSpace(unauthorizedExisting.Body.String()) != strings.TrimSpace(unauthorizedMissing.Body.String()) {
		t.Fatalf("import preview disclosed unauthorized schema object existence: existing=%s missing=%s", unauthorizedExisting.Body.String(), unauthorizedMissing.Body.String())
	}
}

func TestKnowledgeReviewFilterDoesNotRevealInaccessibleMatches(t *testing.T) {
	env := newTestEnv(t)
	admin := env.seedAdmin(t)
	ctx := context.Background()
	serviceConfig := &model.ServiceConfig{Name: "knowledge-review-scope-test", Driver: "sqlite", DSN: ":memory:", IsActive: true}
	if err := env.store.CreateService(ctx, serviceConfig); err != nil {
		t.Fatal(err)
	}
	role := &model.Role{Name: "Scoped Knowledge Manager", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{{ServiceName: serviceConfig.Name, Component: "_knowledge/public_table", PermissionID: "knowledge.publish", RequestorMask: model.RequestorAPI}}); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_knowledge_review_scope_key_123456"
	if err := env.store.CreateAPIKey(ctx, &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "scope test", RoleID: role.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	_, err := env.store.CreateKnowledge(ctx, serviceConfig.ID, knowledge.ExchangeItem{
		Key: "hidden-table", Kind: "B", Locale: "en-US", Title: "unique hidden review phrase", Targets: []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "secret_table", Role: "primary"}},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: knowledge.SchemaVersion,
		Payload: map[string]any{"object_type": "table", "chinese_name": "隐藏表", "purpose": "scope test", "grain": "one row", "category": "master", "common_filters": []any{}, "recommendation": "normal"},
	}, nil, admin.ID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/system/knowledge/service/" + serviceConfig.Name + "/review/preview"
	blocked := env.doAPIKey(t, http.MethodPost, path, jsonBody(t, map[string]any{"action": "approve", "q": "unique hidden review phrase"}), secret)
	noMatch := env.doAPIKey(t, http.MethodPost, path, jsonBody(t, map[string]any{"action": "approve", "q": "phrase that has no matching item"}), secret)
	assertStatus(t, blocked, http.StatusNotFound)
	assertStatus(t, noMatch, http.StatusNotFound)
	if strings.TrimSpace(blocked.Body.String()) != strings.TrimSpace(noMatch.Body.String()) {
		t.Fatalf("review filter disclosed hidden-match existence: blocked=%s no_match=%s", blocked.Body.String(), noMatch.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Service management tests
// ---------------------------------------------------------------------------

func TestServiceCRUD(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// --- Create ---
	createBody := jsonBody(t, map[string]interface{}{
		"name":   "testdb",
		"label":  "Test Database",
		"driver": "postgres",
		"dsn":    "postgres://localhost:5432/test",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/service", createBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "testdb" {
		t.Errorf("created name = %v, want testdb", created["name"])
	}
	if created["driver"] != "postgres" {
		t.Errorf("created driver = %v, want postgres", created["driver"])
	}
	if created["is_active"] != true {
		t.Errorf("created is_active = %v, want true", created["is_active"])
	}

	// --- List ---
	rr = env.doAuth(t, "GET", "/api/v1/system/service", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
		Meta     map[string]interface{}   `json:"meta"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}
	if listResp.Resource[0]["name"] != "testdb" {
		t.Errorf("list[0].name = %v, want testdb", listResp.Resource[0]["name"])
	}

	// --- Get by name ---
	rr = env.doAuth(t, "GET", "/api/v1/system/service/testdb", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var getResp map[string]interface{}
	decodeJSON(t, rr, &getResp)
	if getResp["name"] != "testdb" {
		t.Errorf("get name = %v, want testdb", getResp["name"])
	}

	// --- Update ---
	updateBody := jsonBody(t, map[string]interface{}{
		"label":     "Updated Database",
		"is_active": true,
	})
	rr = env.doAuth(t, "PUT", "/api/v1/system/service/testdb", updateBody, token)
	assertStatus(t, rr, http.StatusOK)

	var updateResp map[string]interface{}
	decodeJSON(t, rr, &updateResp)
	if updateResp["label"] != "Updated Database" {
		t.Errorf("update label = %v, want Updated Database", updateResp["label"])
	}

	// --- Delete ---
	rr = env.doAuth(t, "DELETE", "/api/v1/system/service/testdb", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var delResp map[string]interface{}
	decodeJSON(t, rr, &delResp)
	if delResp["success"] != true {
		t.Errorf("delete success = %v, want true", delResp["success"])
	}

	// Verify deleted.
	rr = env.doAuth(t, "GET", "/api/v1/system/service/testdb", nil, token)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestCreateService_Validation(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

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
			rr := env.doAuth(t, "POST", "/api/v1/system/service", jsonBody(t, tt.body), token)
			assertStatus(t, rr, http.StatusBadRequest)
		})
	}
}

func TestCreateService_DuplicateName(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"name":   "dupdb",
		"label":  "First",
		"driver": "postgres",
		"dsn":    "postgres://localhost/test",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/service", body, token)
	assertStatus(t, rr, http.StatusCreated)

	body = jsonBody(t, map[string]interface{}{
		"name":   "dupdb",
		"label":  "Second",
		"driver": "mysql",
		"dsn":    "root@tcp(localhost)/test",
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/service", body, token)
	assertStatus(t, rr, http.StatusConflict)
}

func TestGetService_NotFound(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	rr := env.doAuth(t, "GET", "/api/v1/system/service/nonexistent", nil, token)
	assertStatus(t, rr, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// Role management tests
// ---------------------------------------------------------------------------

func TestRoleCRUD(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// --- Create ---
	createBody := jsonBody(t, map[string]interface{}{
		"name":        "readonly",
		"description": "Read-only access to all services",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/role", createBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "readonly" {
		t.Errorf("created name = %v, want readonly", created["name"])
	}
	if created["is_active"] != true {
		t.Errorf("created is_active = %v, want true", created["is_active"])
	}
	roleID := created["id"]

	// --- List ---
	rr = env.doAuth(t, "GET", "/api/v1/system/role", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}

	// --- Get ---
	roleIDStr := fmt.Sprintf("%v", roleID)
	rr = env.doAuth(t, "GET", "/api/v1/system/role/"+roleIDStr, nil, token)
	assertStatus(t, rr, http.StatusOK)

	var getResp map[string]interface{}
	decodeJSON(t, rr, &getResp)
	if getResp["name"] != "readonly" {
		t.Errorf("get name = %v, want readonly", getResp["name"])
	}

	// --- Update ---
	updateBody := jsonBody(t, map[string]interface{}{
		"name":        "read-write",
		"description": "Updated description",
		"is_active":   true,
	})
	rr = env.doAuth(t, "PUT", "/api/v1/system/role/"+roleIDStr, updateBody, token)
	assertStatus(t, rr, http.StatusOK)

	var updateResp map[string]interface{}
	decodeJSON(t, rr, &updateResp)
	if updateResp["name"] != "read-write" {
		t.Errorf("update name = %v, want read-write", updateResp["name"])
	}

	// Permanent deletion requires an inactive role.
	deactivateBody := jsonBody(t, map[string]interface{}{"is_active": false})
	rr = env.doAuth(t, "PUT", "/api/v1/system/role/"+roleIDStr, deactivateBody, token)
	assertStatus(t, rr, http.StatusOK)

	// --- Delete ---
	rr = env.doAuth(t, "DELETE", "/api/v1/system/role/"+roleIDStr, nil, token)
	assertStatus(t, rr, http.StatusOK)

	var delResp map[string]interface{}
	decodeJSON(t, rr, &delResp)
	if delResp["success"] != true {
		t.Errorf("delete success = %v, want true", delResp["success"])
	}

	// Verify deleted.
	rr = env.doAuth(t, "GET", "/api/v1/system/role/"+roleIDStr, nil, token)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestCreateRole_MissingName(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"description": "no name provided",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/role", body, token)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestCreateRole_WithAccessRules(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"name":        "custom",
		"description": "Custom role with access",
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
	rr := env.doAuth(t, "POST", "/api/v1/system/role", body, token)
	assertStatus(t, rr, http.StatusCreated)

	var created map[string]interface{}
	decodeJSON(t, rr, &created)
	if created["name"] != "custom" {
		t.Errorf("name = %v, want custom", created["name"])
	}
}

// ---------------------------------------------------------------------------
// Admin management tests
// ---------------------------------------------------------------------------

func TestAdminCRUD(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// --- List (should include the seed admin) ---
	rr := env.doAuth(t, "GET", "/api/v1/system/admin", nil, token)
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

	// --- Create a second admin ---
	createBody := jsonBody(t, map[string]interface{}{
		"email":    "admin2@example.com",
		"password": "anothersecretpassword",
		"name":     "Second Admin",
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/admin", createBody, token)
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
	rr = env.doAuth(t, "GET", "/api/v1/system/admin", nil, token)
	assertStatus(t, rr, http.StatusOK)
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 2 {
		t.Errorf("list count = %d, want 2", len(listResp.Resource))
	}

	// --- New admin can log in ---
	loginBody := jsonBody(t, map[string]string{
		"email":    "admin2@example.com",
		"password": "anothersecretpassword",
	})
	rr = env.do(t, "POST", "/api/v1/system/admin/session", loginBody, nil)
	assertStatus(t, rr, http.StatusOK)
}

func TestCreateAdmin_Validation(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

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
			rr := env.doAuth(t, "POST", "/api/v1/system/admin", jsonBody(t, tt.body), token)
			assertStatus(t, rr, http.StatusBadRequest)
		})
	}
}

func TestCreateAdmin_DuplicateEmail(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"email":    "admin@example.com",
		"password": "duplicatepassword",
		"name":     "Duplicate",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/admin", body, token)
	assertStatus(t, rr, http.StatusConflict)
}

// ---------------------------------------------------------------------------
// API key management tests
// ---------------------------------------------------------------------------

func TestAPIKeyCRUD(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// Create a role first (required for API keys).
	roleBody := jsonBody(t, map[string]interface{}{
		"name": "apitest",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/role", roleBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var roleResp map[string]interface{}
	decodeJSON(t, rr, &roleResp)
	roleID := roleResp["id"]

	// --- Create API key ---
	createBody := jsonBody(t, map[string]interface{}{
		"label":   "Test Key",
		"role_id": roleID,
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/api-key", createBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var keyResp struct {
		ID        int64  `json:"id"`
		Key       string `json:"api_key"`
		KeyPrefix string `json:"key_prefix"`
		Label     string `json:"label"`
		RoleID    int64  `json:"role_id"`
		IsActive  bool   `json:"is_active"`
	}
	decodeJSON(t, rr, &keyResp)

	if keyResp.Key == "" {
		t.Fatal("expected non-empty api_key")
	}
	if keyResp.Label != "Test Key" {
		t.Errorf("label = %q, want %q", keyResp.Label, "Test Key")
	}
	if !keyResp.IsActive {
		t.Error("expected is_active = true")
	}
	if keyResp.KeyPrefix == "" {
		t.Error("expected non-empty key_prefix")
	}

	// --- List ---
	rr = env.doAuth(t, "GET", "/api/v1/system/api-key", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var listResp struct {
		Resource []map[string]interface{} `json:"resource"`
	}
	decodeJSON(t, rr, &listResp)
	if len(listResp.Resource) != 1 {
		t.Fatalf("list count = %d, want 1", len(listResp.Resource))
	}

	// --- Revoke ---
	revokeURL := fmt.Sprintf("/api/v1/system/api-key/%d", keyResp.ID)
	rr = env.doAuth(t, "DELETE", revokeURL, nil, token)
	assertStatus(t, rr, http.StatusOK)

	var revokeResp map[string]interface{}
	decodeJSON(t, rr, &revokeResp)
	if revokeResp["success"] != true {
		t.Errorf("revoke success = %v, want true", revokeResp["success"])
	}
}

func TestCreateAPIKey_MissingRoleID(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"label": "No Role",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/api-key", body, token)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestCreateAPIKey_NonexistentRole(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	body := jsonBody(t, map[string]interface{}{
		"label":   "Bad Role",
		"role_id": 99999,
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/api-key", body, token)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestRevokeAPIKey_NotFound(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	rr := env.doAuth(t, "DELETE", "/api/v1/system/api-key/99999", nil, token)
	assertStatus(t, rr, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// API key authentication for service endpoints
// ---------------------------------------------------------------------------

func TestServiceEndpoint_APIKeyAuth(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Create a role and API key.
	ctx := context.Background()
	role := &model.Role{Name: "reader", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	// RBAC is fail-closed: a role with no access rules grants nothing, so
	// grant GET on every service/component to let the key reach the handler.
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{
		{ServiceName: "*", Component: "*", VerbMask: model.VerbGet},
	}); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	rawKey := "faucet_integrationtestapikey12345"
	keyHash := config.HashAPIKey(rawKey)
	apiKey := &model.APIKey{
		KeyHash:   keyHash,
		KeyPrefix: rawKey[:15],
		Label:     "integration-test",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// With a valid API key, the request should reach the handler
	// (will get 404 because no service is registered in the registry).
	rr := env.doAPIKey(t, "GET", "/api/v1/myservice/_table", nil, rawKey)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestServiceEndpoint_InvalidAPIKey(t *testing.T) {
	env := newTestEnv(t)

	rr := env.doAPIKey(t, "GET", "/api/v1/myservice/_table", nil, "faucet_invalid_key_here")
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestServiceEndpoint_Unauthenticated(t *testing.T) {
	env := newTestEnv(t)

	// No auth headers at all.
	rr := env.do(t, "GET", "/api/v1/myservice/_table", nil, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestServiceEndpoint_RevokedAPIKey(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()

	role := &model.Role{Name: "revoketest", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	rawKey := "faucet_revokedkeytest0987654321"
	keyHash := config.HashAPIKey(rawKey)
	apiKey := &model.APIKey{
		KeyHash:   keyHash,
		KeyPrefix: rawKey[:15],
		Label:     "revoke-test",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// Revoke the key.
	if err := env.store.RevokeAPIKey(ctx, apiKey.ID); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}

	rr := env.doAPIKey(t, "GET", "/api/v1/myservice/_table", nil, rawKey)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestServiceEndpoint_JWTAuth(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// Admin JWT should also work for service endpoints (returns 404 since
	// no service is registered, but should not be 401).
	rr := env.doAuth(t, "GET", "/api/v1/myservice/_table", nil, token)
	assertStatus(t, rr, http.StatusNotFound)
}

// ---------------------------------------------------------------------------
// OpenAPI spec endpoint
// ---------------------------------------------------------------------------

func TestOpenAPISpec(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/openapi.json", nil, nil)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "application/json")

	var spec map[string]interface{}
	decodeJSON(t, rr, &spec)

	if spec["openapi"] != "3.1.0" {
		t.Errorf("openapi version = %v, want 3.1.0", spec["openapi"])
	}
	info, ok := spec["info"].(map[string]interface{})
	if !ok {
		t.Fatal("expected info to be an object")
	}
	if info["title"] != "Faucet API" {
		t.Errorf("info.title = %v, want Faucet API", info["title"])
	}
}

// ---------------------------------------------------------------------------
// Admin UI placeholder endpoints
// ---------------------------------------------------------------------------

func TestAdminUIEndpoint(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/admin", nil, nil)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "text/html; charset=utf-8")
}

func TestSetupEndpoint(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/setup", nil, nil)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "text/html; charset=utf-8")
}

// ---------------------------------------------------------------------------
// CORS headers test
// ---------------------------------------------------------------------------

func TestCORSHeaders(t *testing.T) {
	env := newTestEnv(t)
	env.server.cfg.CORSOrigins = []string{"http://localhost:3000"}

	rr := env.do(t, "OPTIONS", "/healthz", nil, map[string]string{
		"Origin":                         "http://localhost:3000",
		"Access-Control-Request-Method":  "GET",
		"Access-Control-Request-Headers": "Authorization,Content-Type,X-API-Key",
	})

	// Chi's CORS handler should return a 2xx for preflight.
	if rr.Code < 200 || rr.Code >= 300 {
		t.Errorf("CORS preflight status = %d, want 2xx", rr.Code)
	}

	acaoHeader := rr.Header().Get("Access-Control-Allow-Origin")
	if acaoHeader == "" {
		t.Error("expected Access-Control-Allow-Origin header")
	}
}

// ---------------------------------------------------------------------------
// Full workflow: login -> create role -> create API key -> use API key
// ---------------------------------------------------------------------------

func TestFullWorkflow(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Step 1: Login
	loginBody := jsonBody(t, map[string]string{
		"email":    "admin@example.com",
		"password": testPassword,
	})
	rr := env.do(t, "POST", "/api/v1/system/admin/session", loginBody, nil)
	assertStatus(t, rr, http.StatusOK)

	var loginResp struct {
		Token string `json:"session_token"`
	}
	decodeJSON(t, rr, &loginResp)
	token := loginResp.Token

	// Step 2: Create a service
	svcBody := jsonBody(t, map[string]interface{}{
		"name":   "demo",
		"label":  "Demo DB",
		"driver": "postgres",
		"dsn":    "postgres://localhost/demo",
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/service", svcBody, token)
	assertStatus(t, rr, http.StatusCreated)

	// Step 3: Create a role. RBAC is fail-closed: a role with no access
	// rules grants nothing, so grant GET on every service/component.
	roleBody := jsonBody(t, map[string]interface{}{
		"name":        "demo-reader",
		"description": "Read access to demo",
		"access": []map[string]interface{}{
			{"service_name": "*", "component": "*", "verb_mask": model.VerbGet},
		},
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/role", roleBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var roleResp map[string]interface{}
	decodeJSON(t, rr, &roleResp)
	roleID := roleResp["id"]

	// Step 4: Create an API key bound to the role
	keyBody := jsonBody(t, map[string]interface{}{
		"label":   "demo-key",
		"role_id": roleID,
	})
	rr = env.doAuth(t, "POST", "/api/v1/system/api-key", keyBody, token)
	assertStatus(t, rr, http.StatusCreated)

	var keyResp struct {
		Key string `json:"api_key"`
	}
	decodeJSON(t, rr, &keyResp)

	if keyResp.Key == "" {
		t.Fatal("expected API key in response")
	}

	// Step 5: Use the API key to access a service endpoint.
	// The request will be authenticated but the service failed to connect,
	// so we expect 503 (not 401 or 404).
	rr = env.doAPIKey(t, "GET", "/api/v1/demo/_table", nil, keyResp.Key)
	assertStatus(t, rr, http.StatusServiceUnavailable)

	// Step 6: Verify the API key cannot access system admin endpoints (403).
	rr = env.doAPIKey(t, "GET", "/api/v1/system/service", nil, keyResp.Key)
	assertStatus(t, rr, http.StatusForbidden)

	// Step 7: Verify the admin JWT can access service endpoints too.
	rr = env.doAuth(t, "GET", "/api/v1/demo/_table", nil, token)
	assertStatus(t, rr, http.StatusServiceUnavailable)
}

// ---------------------------------------------------------------------------
// Error response format test
// ---------------------------------------------------------------------------

func TestErrorResponseFormat(t *testing.T) {
	env := newTestEnv(t)

	// Hit a route that will return an error (unauthenticated).
	rr := env.do(t, "GET", "/api/v1/system/service", nil, nil)
	assertStatus(t, rr, http.StatusUnauthorized)

	var errResp struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decodeJSON(t, rr, &errResp)

	if errResp.Error.Code != 401 {
		t.Errorf("error.code = %d, want 401", errResp.Error.Code)
	}
	if errResp.Error.Message == "" {
		t.Error("expected non-empty error.message")
	}
}

// ---------------------------------------------------------------------------
// Method not allowed
// ---------------------------------------------------------------------------

func TestMethodNotAllowed(t *testing.T) {
	env := newTestEnv(t)

	// PATCH /healthz is not defined.
	rr := env.do(t, "PATCH", "/healthz", nil, nil)
	if rr.Code != http.StatusMethodNotAllowed && rr.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 405 or 404", rr.Code)
	}
}

// ---------------------------------------------------------------------------
// Request with invalid JSON body
// ---------------------------------------------------------------------------

func TestInvalidJSONBody(t *testing.T) {
	env := newTestEnv(t)

	body := bytes.NewBufferString("{invalid json")
	rr := env.do(t, "POST", "/api/v1/system/admin/session", body, nil)
	assertStatus(t, rr, http.StatusBadRequest)
}

// ---------------------------------------------------------------------------
// MCP info endpoint tests
// ---------------------------------------------------------------------------

func TestMCPInfo(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	rr := env.doAuth(t, "GET", "/api/v1/system/mcp", nil, token)
	assertStatus(t, rr, http.StatusOK)
	assertContentType(t, rr, "application/json")

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)

	// Verify top-level fields
	if resp["server_name"] != "Faucet Database API" {
		t.Errorf("server_name = %v, want Faucet Database API", resp["server_name"])
	}
	if resp["server_version"] != "dev" {
		t.Errorf("server_version = %v, want 0.1.0", resp["server_version"])
	}

	// Verify transports
	transports, ok := resp["transports"].([]interface{})
	if !ok {
		t.Fatal("expected transports to be an array")
	}
	if len(transports) != 2 {
		t.Errorf("transports count = %d, want 2", len(transports))
	}

	// Verify tools
	tools, ok := resp["tools"].([]interface{})
	if !ok {
		t.Fatal("expected tools to be an array")
	}
	if len(tools) < 8 {
		t.Errorf("tools count = %d, want >= 8", len(tools))
	}

	// Verify resources
	resources, ok := resp["resources"].([]interface{})
	if !ok {
		t.Fatal("expected resources to be an array")
	}
	if len(resources) != 2 {
		t.Errorf("resources count = %d, want 2", len(resources))
	}

	// Verify services is an array (empty since no services configured)
	services, ok := resp["services"].([]interface{})
	if !ok {
		t.Fatal("expected services to be an array")
	}
	if len(services) != 0 {
		t.Errorf("services count = %d, want 0 (no services configured)", len(services))
	}
}

func TestMCPInfo_Unauthenticated(t *testing.T) {
	env := newTestEnv(t)

	rr := env.do(t, "GET", "/api/v1/system/mcp", nil, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestMCPInfo_WithServices(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// Create a service
	svcBody := jsonBody(t, map[string]interface{}{
		"name":   "testpg",
		"label":  "Test PG",
		"driver": "postgres",
		"dsn":    "postgres://localhost/test",
	})
	rr := env.doAuth(t, "POST", "/api/v1/system/service", svcBody, token)
	assertStatus(t, rr, http.StatusCreated)

	// Get MCP info — should now include the service
	rr = env.doAuth(t, "GET", "/api/v1/system/mcp", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)

	services, ok := resp["services"].([]interface{})
	if !ok {
		t.Fatal("expected services to be an array")
	}
	if len(services) != 1 {
		t.Fatalf("services count = %d, want 1", len(services))
	}

	svc, ok := services[0].(map[string]interface{})
	if !ok {
		t.Fatal("expected service to be an object")
	}
	if svc["name"] != "testpg" {
		t.Errorf("service name = %v, want testpg", svc["name"])
	}
	if svc["driver"] != "postgres" {
		t.Errorf("service driver = %v, want postgres", svc["driver"])
	}
}

func TestMCPInfo_ToolStructure(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	rr := env.doAuth(t, "GET", "/api/v1/system/mcp", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)

	tools := resp["tools"].([]interface{})

	// Check that each tool has the expected fields
	for i, raw := range tools {
		tool, ok := raw.(map[string]interface{})
		if !ok {
			t.Fatalf("tool[%d] is not an object", i)
		}
		if _, ok := tool["name"].(string); !ok {
			t.Errorf("tool[%d].name is not a string", i)
		}
		if _, ok := tool["description"].(string); !ok {
			t.Errorf("tool[%d].description is not a string", i)
		}
		if _, ok := tool["read_only"].(bool); !ok {
			t.Errorf("tool[%d].read_only is not a bool", i)
		}
	}

	// Verify specific tools exist
	toolNames := make(map[string]bool)
	for _, raw := range tools {
		tool := raw.(map[string]interface{})
		toolNames[tool["name"].(string)] = true
	}

	expectedTools := []string{
		"faucet_search_knowledge",
		"faucet_get_knowledge",
		"faucet_list_services",
		"faucet_list_tables",
		"faucet_search_schema",
		"faucet_describe_table",
		"faucet_describe_tables",
		"faucet_query",
		"faucet_insert",
		"faucet_update",
		"faucet_delete",
		"faucet_raw_sql",
	}
	for _, name := range expectedTools {
		if !toolNames[name] {
			t.Errorf("missing expected tool: %s", name)
		}
	}
}

func TestMCPInfo_EndpointField(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	rr := env.doAuth(t, "GET", "/api/v1/system/mcp", nil, token)
	assertStatus(t, rr, http.StatusOK)

	var resp map[string]interface{}
	decodeJSON(t, rr, &resp)

	// Verify mcp_endpoint field is present
	endpoint, ok := resp["mcp_endpoint"].(string)
	if !ok || endpoint == "" {
		t.Error("expected non-empty mcp_endpoint field")
	}

	// Verify HTTP transport is first (prioritized)
	transports, ok := resp["transports"].([]interface{})
	if !ok || len(transports) < 2 {
		t.Fatal("expected at least 2 transports")
	}
	first := transports[0].(map[string]interface{})
	if first["type"] != "http" {
		t.Errorf("first transport type = %v, want http (should be prioritized)", first["type"])
	}
	if first["endpoint"] == nil || first["endpoint"] == "" {
		t.Error("http transport should have an endpoint field")
	}

	// Verify stdio transport is second
	second := transports[1].(map[string]interface{})
	if second["type"] != "stdio" {
		t.Errorf("second transport type = %v, want stdio", second["type"])
	}
}

func TestMCPInfoReceivesConfiguredTrustedProxies(t *testing.T) {
	prefixes, err := ParseTrustedProxies([]string{"10.8.0.0/16"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.TrustedProxies = prefixes
	env := newTestEnvWithConfig(t, cfg, io.Discard)
	env.seedAdmin(t)
	token := env.adminToken(t)

	req := httptest.NewRequest(http.MethodGet, "http://faucet-internal:8080/api/v1/system/mcp", nil)
	req.RemoteAddr = "10.8.4.5:12345"
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "faucet.example")
	rr := httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusOK)

	var response map[string]interface{}
	decodeJSON(t, rr, &response)
	if got := response["mcp_endpoint"]; got != "https://faucet.example/mcp" {
		t.Fatalf("mcp_endpoint = %v, want https://faucet.example/mcp", got)
	}
}

// ---------------------------------------------------------------------------
// MCP HTTP endpoint tests
// ---------------------------------------------------------------------------

func TestMCPEndpoint_Unauthenticated(t *testing.T) {
	env := newTestEnv(t)

	// POST to /mcp without auth should return 401
	body := jsonBody(t, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]interface{}{
				"name":    "test",
				"version": "1.0",
			},
		},
	})
	rr := env.do(t, "POST", "/mcp", body, nil)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestMCPEndpoint_WithAPIKey(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Create a role and API key
	ctx := context.Background()
	role := &model.Role{Name: "mcp-test", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	rawKey := "faucet_mcptest1234567890abcdefgh"
	keyHash := config.HashAPIKey(rawKey)
	apiKey := &model.APIKey{
		KeyHash:   keyHash,
		KeyPrefix: rawKey[:15],
		Label:     "mcp-test",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// POST MCP initialize with API key should succeed (not 401)
	body := jsonBody(t, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]interface{}{
				"name":    "test",
				"version": "1.0",
			},
		},
	})
	rr := env.doAPIKey(t, "POST", "/mcp", body, rawKey)

	// Should not be 401 or 403 — the MCP handler should process it
	if rr.Code == http.StatusUnauthorized || rr.Code == http.StatusForbidden {
		t.Errorf("MCP endpoint returned %d with valid API key, expected 200", rr.Code)
	}

	// Should return a JSON-RPC response with server info
	var resp map[string]interface{}
	if err := json.NewDecoder(rr.Body).Decode(&resp); err == nil {
		if result, ok := resp["result"].(map[string]interface{}); ok {
			if serverInfo, ok := result["serverInfo"].(map[string]interface{}); ok {
				if serverInfo["name"] != "Faucet Database API" {
					t.Errorf("serverInfo.name = %v, want Faucet Database API", serverInfo["name"])
				}
			}
		}
	}
}

func TestMCPEndpoint_WithJWTRejectedAndAPIKeyAccepted(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// Admin JWTs are reserved for management endpoints and must be rejected by MCP.
	body := jsonBody(t, map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]interface{}{},
			"clientInfo": map[string]interface{}{
				"name":    "test",
				"version": "1.0",
			},
		},
	})
	rr := env.doAuth(t, "POST", "/mcp", body, token)
	assertStatus(t, rr, http.StatusUnauthorized)

	key := createRoleWithKey(t, env, "mcp-jwt-replacement", "faucet_mcp_jwt_replacement_00001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbAll}})
	keyResponse := env.doAPIKey(t, "POST", "/mcp", bytes.NewReader(jsonBody(t, map[string]interface{}{
		"jsonrpc": "2.0", "id": 2, "method": "initialize",
		"params": map[string]interface{}{"protocolVersion": "2025-03-26", "capabilities": map[string]interface{}{}, "clientInfo": map[string]string{"name": "test", "version": "1.0"}},
	}).Bytes()), key)
	if keyResponse.Code != http.StatusOK {
		t.Fatalf("MCP endpoint returned %d with a valid API key, body=%s", keyResponse.Code, keyResponse.Body.String())
	}
}

func TestMCPEndpoint_InvalidMethod(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	// PATCH /mcp should not be handled
	rr := env.doAuth(t, "PATCH", "/mcp", nil, token)
	if rr.Code == http.StatusOK {
		t.Errorf("PATCH /mcp should not return 200, got %d", rr.Code)
	}
}

// ---------------------------------------------------------------------------
// MCP end-to-end protocol tests using the mcp-go client library.
// These verify the full flow: initialize → tool discovery → tool execution.
// ---------------------------------------------------------------------------

func TestMCPEndpoint_E2E_FullProtocolFlow(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	apiKey := createRoleWithKey(t, env, "mcp-full-protocol", "faucet_mcp_full_protocol_key_001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbAll}})

	// Start a real HTTP server so the mcp-go client can connect
	ts := httptest.NewServer(env.server.Router())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Create a Streamable HTTP MCP client with auth header
	mcpClient, err := mcpClient.NewStreamableHttpClient(
		ts.URL+"/mcp",
		mcpTransport.WithHTTPHeaders(map[string]string{
			"X-API-Key": apiKey,
		}),
	)
	if err != nil {
		t.Fatalf("NewStreamableHttpClient: %v", err)
	}

	// Start the transport
	if err := mcpClient.Start(ctx); err != nil {
		t.Fatalf("client.Start: %v", err)
	}
	defer mcpClient.Close()

	// Step 1: Initialize
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{
		Name:    "e2e-test",
		Version: "1.0.0",
	}
	initResult, err := mcpClient.Initialize(ctx, initReq)
	if err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	if initResult.ServerInfo.Name != "Faucet Database API" {
		t.Errorf("ServerInfo.Name = %q, want %q", initResult.ServerInfo.Name, "Faucet Database API")
	}
	if initResult.ServerInfo.Version != fmcp.Version {
		t.Errorf("ServerInfo.Version = %q, want %q", initResult.ServerInfo.Version, fmcp.Version)
	}

	// Step 2: List tools
	toolsResult, err := mcpClient.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	if len(toolsResult.Tools) != 12 {
		t.Errorf("got %d tools, want 12", len(toolsResult.Tools))
	}

	// Verify expected tool names are present
	expectedTools := map[string]bool{
		"faucet_list_services":    false,
		"faucet_list_tables":      false,
		"faucet_search_schema":    false,
		"faucet_describe_table":   false,
		"faucet_describe_tables":  false,
		"faucet_query":            false,
		"faucet_insert":           false,
		"faucet_update":           false,
		"faucet_delete":           false,
		"faucet_raw_sql":          false,
		"faucet_search_knowledge": false,
		"faucet_get_knowledge":    false,
	}
	for _, tool := range toolsResult.Tools {
		if _, ok := expectedTools[tool.Name]; ok {
			expectedTools[tool.Name] = true
		}
	}
	for name, found := range expectedTools {
		if !found {
			t.Errorf("expected tool %q not found in tools/list", name)
		}
	}

	// Step 3: Call faucet_list_services (should work even with no connected DBs)
	callResult, err := mcpClient.CallTool(ctx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      "faucet_list_services",
			Arguments: map[string]interface{}{},
		},
	})
	if err != nil {
		t.Fatalf("CallTool(faucet_list_services): %v", err)
	}

	if len(callResult.Content) == 0 {
		t.Fatal("faucet_list_services returned no content")
	}
	// Content should be a TextContent item
	if _, ok := callResult.Content[0].(mcp.TextContent); !ok {
		t.Errorf("content[0] type = %T, want mcp.TextContent", callResult.Content[0])
	}

	// Step 4: List resources
	resourcesResult, err := mcpClient.ListResources(ctx, mcp.ListResourcesRequest{})
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}

	foundServicesResource := false
	for _, r := range resourcesResult.Resources {
		if r.URI == "faucet://services" {
			foundServicesResource = true
			if r.MIMEType != "application/json" {
				t.Errorf("services resource MIMEType = %q, want %q", r.MIMEType, "application/json")
			}
		}
	}
	if !foundServicesResource {
		t.Error("faucet://services resource not found in resources/list")
	}

	// Step 5: Read the services resource
	readResult, err := mcpClient.ReadResource(ctx, mcp.ReadResourceRequest{
		Params: mcp.ReadResourceParams{
			URI: "faucet://services",
		},
	})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(readResult.Contents) == 0 {
		t.Fatal("ReadResource returned no contents")
	}

	// Step 6: Ping
	if err := mcpClient.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
}

func TestMCPEndpoint_E2E_ToolAnnotations(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	apiKey := createRoleWithKey(t, env, "mcp-annotations", "faucet_mcp_annotations_key_0001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbAll}})

	ts := httptest.NewServer(env.server.Router())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mcpC, err := mcpClient.NewStreamableHttpClient(
		ts.URL+"/mcp",
		mcpTransport.WithHTTPHeaders(map[string]string{
			"X-API-Key": apiKey,
		}),
	)
	if err != nil {
		t.Fatalf("NewStreamableHttpClient: %v", err)
	}
	if err := mcpC.Start(ctx); err != nil {
		t.Fatalf("client.Start: %v", err)
	}
	defer mcpC.Close()

	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "annotation-test", Version: "1.0.0"}
	if _, err := mcpC.Initialize(ctx, initReq); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	toolsResult, err := mcpC.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	readOnlyTools := map[string]bool{
		"faucet_list_services":   true,
		"faucet_list_tables":     true,
		"faucet_search_schema":   true,
		"faucet_describe_table":  true,
		"faucet_describe_tables": true,
		"faucet_query":           true,
		"faucet_raw_sql":         false, // arbitrary SQL may modify data
	}
	mutatingTools := map[string]bool{
		"faucet_insert": true,
		"faucet_update": true,
		"faucet_delete": true,
	}

	for _, tool := range toolsResult.Tools {
		if tool.Annotations.ReadOnlyHint == nil {
			t.Errorf("tool %q has nil ReadOnlyHint annotation", tool.Name)
			continue
		}
		if readOnlyTools[tool.Name] && !*tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %q should be read-only but ReadOnlyHint=false", tool.Name)
		}
		if mutatingTools[tool.Name] && *tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %q should be mutating but ReadOnlyHint=true", tool.Name)
		}
	}
}

func TestMCPEndpoint_E2E_APIKeyAuth(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Create role + API key
	ctx := context.Background()
	role := &model.Role{Name: "e2e-mcp", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	rawKey := "faucet_e2e_mcp_test_key_1234567"
	apiKey := &model.APIKey{
		KeyHash:   config.HashAPIKey(rawKey),
		KeyPrefix: rawKey[:15],
		Label:     "e2e-mcp",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	ts := httptest.NewServer(env.server.Router())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// Connect with API key auth
	mcpC, err := mcpClient.NewStreamableHttpClient(
		ts.URL+"/mcp",
		mcpTransport.WithHTTPHeaders(map[string]string{
			"X-API-Key": rawKey,
		}),
	)
	if err != nil {
		t.Fatalf("NewStreamableHttpClient: %v", err)
	}
	if err := mcpC.Start(ctx); err != nil {
		t.Fatalf("client.Start: %v", err)
	}
	defer mcpC.Close()

	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "apikey-test", Version: "1.0.0"}
	result, err := mcpC.Initialize(ctx, initReq)
	if err != nil {
		t.Fatalf("Initialize with API key: %v", err)
	}
	if result.ServerInfo.Name != "Faucet Database API" {
		t.Errorf("ServerInfo.Name = %q, want %q", result.ServerInfo.Name, "Faucet Database API")
	}

	// Verify we can list tools via API key auth
	toolsResult, err := mcpC.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools with API key: %v", err)
	}
	if len(toolsResult.Tools) != 12 {
		t.Errorf("got %d tools via API key, want 12", len(toolsResult.Tools))
	}
}

func TestAPIKeyRenamePreservesRESTAndMCPAuthentication(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)
	t.Cleanup(env.registry.CloseAll)

	stored, err := env.store.GetAPIKeyByHash(context.Background(), config.HashAPIKey(rawKey))
	if err != nil {
		t.Fatalf("GetAPIKeyByHash: %v", err)
	}
	adminToken := env.adminToken(t)
	rr := env.doAuth(t, http.MethodPut, fmt.Sprintf("/api/v1/system/api-key/%d", stored.ID), jsonBody(t, map[string]string{
		"label": "改名后的数据库读取密钥",
	}), adminToken)
	assertStatus(t, rr, http.StatusOK)

	// The original plaintext key still authenticates the same authorized data route.
	rr = env.doAPIKey(t, http.MethodGet, "/api/v1/testdb/_table/users", nil, rawKey)
	assertStatus(t, rr, http.StatusOK)
	var rows model.ListResponse
	decodeJSON(t, rr, &rows)
	if rows.Meta == nil || rows.Meta.Count != 3 {
		t.Fatalf("REST query after rename returned metadata %+v, want 3 rows", rows.Meta)
	}

	// Verify the original key also completes a real Streamable HTTP MCP handshake.
	ts := httptest.NewServer(env.server.Router())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	mcpC, err := mcpClient.NewStreamableHttpClient(ts.URL+"/mcp", mcpTransport.WithHTTPHeaders(map[string]string{
		"X-API-Key": rawKey,
	}))
	if err != nil {
		t.Fatalf("NewStreamableHttpClient: %v", err)
	}
	if err := mcpC.Start(ctx); err != nil {
		t.Fatalf("MCP Start with original key after rename: %v", err)
	}
	defer mcpC.Close()
	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{Name: "apikey-rename-regression", Version: "1.0.0"}
	if _, err := mcpC.Initialize(ctx, initReq); err != nil {
		t.Fatalf("MCP Initialize with original key after rename: %v", err)
	}
	if _, err := mcpC.ListTools(ctx, mcp.ListToolsRequest{}); err != nil {
		t.Fatalf("MCP ListTools with original key after rename: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Data API integration tests (filter-based PATCH, error codes, CRUD)
// ---------------------------------------------------------------------------

// newTestEnvWithSQLite sets up a test environment with a real in-memory SQLite
// database containing test tables and data.
func newTestEnvWithSQLite(t *testing.T) (*testEnv, string) {
	t.Helper()
	env := newTestEnv(t)
	env.seedAdmin(t)

	// Register the sqlite driver and connect an in-memory database.
	env.registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	if err := env.registry.Connect("testdb", connector.ConnectionConfig{
		Driver: "sqlite",
		DSN:    ":memory:",
	}); err != nil {
		t.Fatalf("connect sqlite: %v", err)
	}

	// Create a test table via raw SQL.
	conn, _ := env.registry.Get("testdb")
	db := conn.DB()
	_, err := db.Exec(`
		CREATE TABLE users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			email TEXT UNIQUE NOT NULL,
			city TEXT,
			active INTEGER DEFAULT 1
		);
		INSERT INTO users (name, email, city, active) VALUES
			('Alice', 'alice@example.com', 'New York', 1),
			('Bob',   'bob@example.com',   'San Francisco', 1),
			('Charlie', 'charlie@example.com', 'Chicago', 1);
	`)
	if err != nil {
		t.Fatalf("seed data: %v", err)
	}

	// Create role + API key so we can test authenticated data access.
	ctx := context.Background()
	role := &model.Role{Name: "tester", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	// RBAC is fail-closed: grant every verb on every service/component so
	// the data API tests can read and write.
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{
		{ServiceName: "*", Component: "*", VerbMask: model.VerbAll},
	}); err != nil {
		t.Fatalf("SetRoleAccess: %v", err)
	}

	rawKey := "faucet_sqltestkey1234567890abcdef"
	apiKey := &model.APIKey{
		KeyHash:   config.HashAPIKey(rawKey),
		KeyPrefix: rawKey[:15],
		Label:     "sql-test",
		RoleID:    role.ID,
		IsActive:  true,
	}
	if err := env.store.CreateAPIKey(ctx, apiKey); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}

	// Also create a service record in config store (needed for service lookup).
	svc := &model.ServiceConfig{
		Name:     "testdb",
		Driver:   "sqlite",
		DSN:      ":memory:",
		IsActive: true,
	}
	if err := env.store.CreateService(ctx, svc); err != nil {
		t.Fatalf("CreateService: %v", err)
	}

	return env, rawKey
}

func TestDataAPI_FilterBasedPATCH(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// PATCH with filter: update city for users in Chicago to Houston
	body := jsonBody(t, map[string]interface{}{
		"city": "Houston",
	})
	rr := env.doAPIKey(t, "PATCH", "/api/v1/testdb/_table/users?filter=city%20%3D%20'Chicago'", body, rawKey)
	assertStatus(t, rr, http.StatusOK)

	var resp model.ListResponse
	decodeJSON(t, rr, &resp)
	if resp.Meta.Count != 1 {
		t.Errorf("expected 1 updated row, got %d", resp.Meta.Count)
	}

	// Verify the update was applied correctly.
	rr = env.doAPIKey(t, "GET", "/api/v1/testdb/_table/users?filter=city%20%3D%20'Houston'&fields=name,city", nil, rawKey)
	assertStatus(t, rr, http.StatusOK)

	decodeJSON(t, rr, &resp)
	if resp.Meta.Count != 1 {
		t.Errorf("expected 1 Houston user, got %d", resp.Meta.Count)
	}
	if len(resp.Resource) > 0 {
		name, _ := resp.Resource[0]["name"].(string)
		if name != "Charlie" {
			t.Errorf("expected Charlie in Houston, got %q", name)
		}
	}
}

func TestDataAPI_IDBasedPATCH(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// PATCH with ?ids=1: update Alice's city
	body := jsonBody(t, map[string]interface{}{
		"city": "Boston",
	})
	rr := env.doAPIKey(t, "PATCH", "/api/v1/testdb/_table/users?ids=1", body, rawKey)
	assertStatus(t, rr, http.StatusOK)

	var resp model.ListResponse
	decodeJSON(t, rr, &resp)
	if resp.Meta.Count != 1 {
		t.Errorf("expected 1 updated row, got %d", resp.Meta.Count)
	}
}

func TestDataAPI_ErrorCode_UniqueConstraint(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// Try to insert a duplicate email.
	body := jsonBody(t, map[string]interface{}{
		"resource": []map[string]interface{}{
			{"name": "Dup", "email": "alice@example.com"},
		},
	})
	rr := env.doAPIKey(t, "POST", "/api/v1/testdb/_table/users", body, rawKey)
	assertStatus(t, rr, http.StatusConflict)
}

func TestDataAPI_ErrorCode_NotNullConstraint(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// Try to insert without required email field.
	body := jsonBody(t, map[string]interface{}{
		"resource": []map[string]interface{}{
			{"name": "NoEmail"},
		},
	})
	rr := env.doAPIKey(t, "POST", "/api/v1/testdb/_table/users", body, rawKey)
	assertStatus(t, rr, http.StatusBadRequest)
}

func TestDataAPI_ErrorCode_TableNotFound(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	rr := env.doAPIKey(t, "GET", "/api/v1/testdb/_table/nonexistent", nil, rawKey)
	assertStatus(t, rr, http.StatusNotFound)
}

func TestDataAPI_Pagination(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// Get page 1 (limit=2, offset=0)
	rr := env.doAPIKey(t, "GET", "/api/v1/testdb/_table/users?limit=2&offset=0&include_count=true", nil, rawKey)
	assertStatus(t, rr, http.StatusOK)

	var resp model.ListResponse
	decodeJSON(t, rr, &resp)
	if len(resp.Resource) != 2 {
		t.Errorf("expected 2 records, got %d", len(resp.Resource))
	}
	if resp.Meta.Total == nil || *resp.Meta.Total != 3 {
		t.Errorf("expected total=3, got %v", resp.Meta.Total)
	}
}

func TestDataAPI_FilterDelete(t *testing.T) {
	env, rawKey := newTestEnvWithSQLite(t)

	// Delete users in San Francisco.
	rr := env.doAPIKey(t, "DELETE", "/api/v1/testdb/_table/users?filter=city%20%3D%20'San%20Francisco'", nil, rawKey)
	assertStatus(t, rr, http.StatusOK)

	// Verify count is now 2.
	rr = env.doAPIKey(t, "GET", "/api/v1/testdb/_table/users?include_count=true", nil, rawKey)
	assertStatus(t, rr, http.StatusOK)

	var resp model.ListResponse
	decodeJSON(t, rr, &resp)
	if resp.Meta.Total == nil || *resp.Meta.Total != 2 {
		t.Errorf("expected 2 remaining users, got %v", resp.Meta.Total)
	}
}
