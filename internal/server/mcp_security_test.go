package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	mcpClient "github.com/mark3labs/mcp-go/client"
	mcpTransport "github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/connector/sqlite"
	"github.com/faucetdb/faucet/internal/model"
)

func TestMCPRejectsAdminJWTAndConflictingCredentials(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	adminToken := env.adminToken(t)
	body := mcpInitializeBody()

	adminResponse := env.doAuth(t, http.MethodPost, "/mcp", bytes.NewReader(body), adminToken)
	assertStatus(t, adminResponse, http.StatusUnauthorized)
	managementResponse := env.doAuth(t, http.MethodGet, "/api/v1/system/info", nil, adminToken)
	assertStatus(t, managementResponse, http.StatusOK)

	key := createRoleWithKey(t, env, "mcp-key-only", "faucet_mcp_key_only_00000000000001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rr := httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusUnauthorized)

	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Add("X-API-Key", key)
	req.Header.Add("X-API-Key", key)
	rr = httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusUnauthorized)
}

func TestMCPHTMLAcceptCannotReachAnonymousSPA(t *testing.T) {
	env := newTestEnv(t)
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	rr := httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusUnauthorized)
	if strings.Contains(strings.ToLower(rr.Header().Get("Content-Type")), "text/html") || strings.Contains(strings.ToLower(rr.Body.String()), "<!doctype html") {
		t.Fatalf("anonymous MCP request received HTML: content-type=%q", rr.Header().Get("Content-Type"))
	}

	uiReq := httptest.NewRequest(http.MethodGet, "/mcp-config", nil)
	uiReq.Header.Set("Accept", "text/html")
	uiResp := httptest.NewRecorder()
	env.server.ServeHTTP(uiResp, uiReq)
	assertStatus(t, uiResp, http.StatusOK)

	noKeyReq := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
	noKeyReq.Header.Set("Mcp-Session-Id", "attacker-supplied-session")
	noKeyResponse := httptest.NewRecorder()
	env.server.ServeHTTP(noKeyResponse, noKeyReq)
	assertStatus(t, noKeyResponse, http.StatusUnauthorized)
}

func TestMCPBodyLimitAndOriginPolicy(t *testing.T) {
	env := newTestEnv(t)
	key := createRoleWithKey(t, env, "mcp-http-guard", "faucet_mcp_http_guard_000000000001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})
	body := bytes.Repeat([]byte("x"), int(env.server.cfg.MaxBodySize)+1)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-API-Key", key)
	rr := httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusBadRequest)
	if !strings.Contains(strings.ToLower(rr.Body.String()), "request body too large") {
		t.Fatalf("oversized request did not return a clear body-limit error: %s", rr.Body.String())
	}

	chunkedReq := httptest.NewRequest(http.MethodPost, "/mcp", io.NopCloser(strings.NewReader(strings.Repeat("x", int(env.server.cfg.MaxBodySize)+1))))
	chunkedReq.ContentLength = -1
	chunkedReq.TransferEncoding = []string{"chunked"}
	chunkedReq.Header.Set("Content-Type", "application/json")
	chunkedReq.Header.Set("X-API-Key", key)
	chunkedResponse := httptest.NewRecorder()
	env.server.ServeHTTP(chunkedResponse, chunkedReq)
	assertStatus(t, chunkedResponse, http.StatusBadRequest)

	req = httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(mcpJSONRPC("tools/list", 1, map[string]interface{}{})))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Origin", "https://attacker.invalid")
	rr = httptest.NewRecorder()
	env.server.ServeHTTP(rr, req)
	assertStatus(t, rr, http.StatusForbidden)
	if rr.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("untrusted origin received CORS permission %q", rr.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestMCPPreflightUsesMCPOriginAllowlist(t *testing.T) {
	env := newTestEnv(t)
	env.server.cfg.MCPAllowedOrigins = []string{"https://mcp.example.com"}
	req := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	req.Header.Set("Origin", "https://mcp.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	response := httptest.NewRecorder()
	env.server.ServeHTTP(response, req)
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://mcp.example.com" {
		t.Fatalf("MCP preflight CORS origin = %q, want configured exact origin", got)
	}
}

func TestMCPHostAllowlistSupportsReverseProxyAndKeepsDefaultProtection(t *testing.T) {
	env := newTestEnv(t)
	key := createRoleWithKey(t, env, "mcp-proxy-host", "faucet_mcp_proxy_host_key_000001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})

	env.server.cfg.MCPAllowedHosts = []string{"faucet.di.syntone.cc"}
	env.server.setupRouter()
	allowed := serveMCPInitializeWithHost(env, key, "FAUCET.DI.SYNTONE.CC:43127", "faucet.di.syntone.cc", nil)
	if allowed.Code != http.StatusOK {
		t.Fatalf("configured proxy Host initialize status=%d body=%s", allowed.Code, allowed.Body.String())
	}

	wrongHost := serveMCPInitializeWithHost(env, key, "attacker.invalid", "faucet.di.syntone.cc", nil)
	if wrongHost.Code != http.StatusForbidden || !strings.Contains(wrongHost.Body.String(), "invalid Host header") {
		t.Fatalf("unlisted Host was not rejected by SDK: status=%d body=%s", wrongHost.Code, wrongHost.Body.String())
	}

	env.server.cfg.MCPAllowedHosts = nil
	env.server.setupRouter()
	defaultProtection := serveMCPInitializeWithHost(env, key, "faucet.di.syntone.cc", "faucet.di.syntone.cc", nil)
	if defaultProtection.Code != http.StatusForbidden || !strings.Contains(defaultProtection.Body.String(), "invalid Host header") {
		t.Fatalf("empty Host allowlist did not retain SDK loopback protection: status=%d body=%s", defaultProtection.Code, defaultProtection.Body.String())
	}
}

func TestMCPHostAndOriginPoliciesRemainIndependent(t *testing.T) {
	env := newTestEnv(t)
	key := createRoleWithKey(t, env, "mcp-host-origin", "faucet_mcp_host_origin_key_00001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})
	env.server.cfg.MCPAllowedHosts = []string{"faucet.di.syntone.cc:443"}
	env.server.cfg.MCPAllowedOrigins = []string{"https://client.example"}
	env.server.setupRouter()

	allowed := serveMCPInitializeWithHost(env, key, "faucet.di.syntone.cc", "faucet.di.syntone.cc", nil)
	if allowed.Code != http.StatusOK {
		t.Fatalf("Host without port did not match SDK's :443 rule: status=%d body=%s", allowed.Code, allowed.Body.String())
	}

	allowedOrigin := serveMCPInitializeWithHost(env, key, "faucet.di.syntone.cc", "faucet.di.syntone.cc", []string{"https://client.example"})
	if allowedOrigin.Code != http.StatusOK {
		t.Fatalf("exact Origin was rejected: status=%d body=%s", allowedOrigin.Code, allowedOrigin.Body.String())
	}

	for _, tc := range []struct {
		name    string
		origins []string
	}{
		{name: "unlisted", origins: []string{"https://attacker.example"}},
		{name: "malformed", origins: []string{"null"}},
		{name: "multiple", origins: []string{"https://client.example", "https://other.example"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := serveMCPInitializeWithHost(env, key, "faucet.di.syntone.cc", "", tc.origins)
			if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), "origin not allowed") {
				t.Fatalf("Origin policy did not reject request: status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}

	wrongHost := serveMCPInitializeWithHost(env, key, "attacker.invalid", "faucet.di.syntone.cc", []string{"https://client.example"})
	if wrongHost.Code != http.StatusForbidden || !strings.Contains(wrongHost.Body.String(), "invalid Host header") {
		t.Fatalf("allowed Origin bypassed Host policy: status=%d body=%s", wrongHost.Code, wrongHost.Body.String())
	}

	wrongPort := serveMCPInitializeWithHost(env, key, "faucet.di.syntone.cc:43127", "", nil)
	if wrongPort.Code != http.StatusForbidden || !strings.Contains(wrongPort.Body.String(), "invalid Host header") {
		t.Fatalf("port-specific Host allowlist accepted another port: status=%d body=%s", wrongPort.Code, wrongPort.Body.String())
	}
}

func serveMCPInitializeWithHost(env *testEnv, key, host, forwardedHost string, origins []string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "http://example.invalid/mcp", bytes.NewReader(mcpInitializeBody()))
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("X-API-Key", key)
	if forwardedHost != "" {
		req.Header.Set("X-Forwarded-Host", forwardedHost)
	}
	for _, origin := range origins {
		req.Header.Add("Origin", origin)
	}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 43127}))
	response := httptest.NewRecorder()
	env.server.ServeHTTP(response, req)
	return response
}

func TestCORSIsDisabledByDefault(t *testing.T) {
	env := newTestEnv(t)
	req := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	req.Header.Set("Origin", "https://unconfigured.example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	response := httptest.NewRecorder()
	env.server.ServeHTTP(response, req)
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("default CORS unexpectedly allowed origin %q", got)
	}
}

func TestMCPRejectsRevokedAndExpiredKeys(t *testing.T) {
	env := newTestEnv(t)
	role := &model.Role{Name: "mcp-expiry-test", IsActive: true}
	if err := env.store.CreateRole(context.Background(), role); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		raw       string
		expiresAt *time.Time
		revoke    bool
	}{
		{name: "revoked", raw: "faucet_mcp_revoked_key_000000001", revoke: true},
		{name: "expired", raw: "faucet_mcp_expired_key_000000001", expiresAt: func() *time.Time { v := time.Now().Add(-time.Hour); return &v }()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := &model.APIKey{KeyHash: config.HashAPIKey(tc.raw), KeyPrefix: tc.raw[:15], Label: tc.name, RoleID: role.ID, IsActive: true, ExpiresAt: tc.expiresAt}
			if err := env.store.CreateAPIKey(context.Background(), key); err != nil {
				t.Fatal(err)
			}
			if tc.revoke {
				if err := env.store.RevokeAPIKey(context.Background(), key.ID); err != nil {
					t.Fatal(err)
				}
			}
			response := env.doAPIKey(t, http.MethodPost, "/mcp", bytes.NewReader(mcpJSONRPC("tools/list", 1, map[string]interface{}{})), tc.raw)
			assertStatus(t, response, http.StatusUnauthorized)
		})
	}
}

func TestMCPReauthenticatesAndUsesCurrentRoleForSessionRequests(t *testing.T) {
	env := setupMCPRBACEnv(t)
	keyA := createRoleWithKey(t, env, "mcp-session-a", "faucet_mcp_session_a_key_0000001", []model.RoleAccess{{ServiceName: mcpRBACService, Component: "*", VerbMask: model.VerbGet}})
	keyB := createRoleWithKey(t, env, "mcp-session-b", "faucet_mcp_session_b_key_0000001", []model.RoleAccess{{ServiceName: "other", Component: "*", VerbMask: model.VerbGet}})
	ts := httptest.NewServer(env.server.Router())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sessionID := "shared-untrusted-session-id"
	clientA, transportA := newMCPClientForSecurityTest(t, ctx, ts.URL, keyA, sessionID)
	clientB, _ := newMCPClientForSecurityTest(t, ctx, ts.URL, keyB, sessionID)
	if transportA.GetSessionId() != sessionID {
		t.Fatalf("client session ID changed unexpectedly: %q", transportA.GetSessionId())
	}

	start := make(chan struct{})
	results := make(chan bool, 2)
	for _, client := range []*mcpClient.Client{clientA, clientB} {
		go func(c *mcpClient.Client) {
			<-start
			result, err := c.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "faucet_query", Arguments: map[string]interface{}{"service": mcpRBACService, "table": "users"}}})
			results <- err == nil && result.IsError
		}(client)
	}
	close(start)
	denied := 0
	for range 2 {
		if <-results {
			denied++
		}
	}
	if denied != 1 {
		t.Fatalf("same-session concurrent calls should yield one authorization denial, got %d", denied)
	}

	roleB, err := env.store.GetRoleByName(ctx, "mcp-session-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, roleB.ID, []model.RoleAccess{{ServiceName: mcpRBACService, Component: "*", VerbMask: model.VerbGet}}); err != nil {
		t.Fatal(err)
	}
	resultB, err := clientB.CallTool(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "faucet_query", Arguments: map[string]interface{}{"service": mcpRBACService, "table": "users"}}})
	if err != nil || resultB.IsError {
		t.Fatalf("updated role was not used on next call: result=%+v err=%v", resultB, err)
	}

	keyRecord, err := env.store.GetAPIKeyByHash(ctx, config.HashAPIKey(keyB))
	if err != nil {
		t.Fatal(err)
	}
	if err := env.store.RevokeAPIKey(ctx, keyRecord.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := clientB.ListTools(ctx, mcp.ListToolsRequest{}); err == nil {
		t.Fatal("revoked key continued to use its existing session")
	}
}

func TestMCPUnavailableServiceErrorDoesNotLeakOtherConnectedServices(t *testing.T) {
	env := setupMCPRBACEnv(t)
	key := createRoleWithKey(t, env, "demo-only", "faucet_mcp_demo_only_key_00000001", []model.RoleAccess{{ServiceName: mcpRBACService, Component: "*", VerbMask: model.VerbGet}})
	if err := env.registry.Disconnect(mcpRBACService); err != nil {
		t.Fatal(err)
	}
	env.registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	const unrelatedService = "other-private-service"
	if err := env.registry.Connect(unrelatedService, connector.ConnectionConfig{Driver: "sqlite", DSN: ":memory:"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.registry.Disconnect(unrelatedService) })

	ts := httptest.NewServer(env.server.Router())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := newMCPAPIKeyClient(t, ctx, ts.URL, key)
	result, message := callTool(t, ctx, client, "faucet_list_tables", map[string]interface{}{"service": mcpRBACService})
	if !result.IsError {
		t.Fatal("expected an unavailable-service tool error")
	}
	if strings.Contains(message, unrelatedService) || strings.Contains(strings.ToLower(message), "available:") {
		t.Fatalf("MCP error leaked another connected service: %q", message)
	}
}

func TestMCPToolAuditLogsAuthorizationAndDurationWithoutSensitiveData(t *testing.T) {
	var logs bytes.Buffer
	env := setupMCPRBACEnvWithLogWriter(t, &logs)
	const (
		rawKey       = "faucet_mcp_audit_secret_key_000001"
		resultSecret = "audit_query_result_secret"
		filterSecret = "audit_sql_parameter_secret"
		sqlSecret    = "audit_raw_sql_secret"
		writeSecret  = "audit_write_payload_secret"
	)
	key := createRoleWithKey(t, env, "mcp-audit-reader", rawKey, []model.RoleAccess{{ServiceName: mcpRBACService, Component: "*", VerbMask: model.VerbGet}})
	conn, err := env.registry.Get(mcpRBACService)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.DB().ExecContext(context.Background(), "INSERT INTO users (name, email) VALUES (?, ?)", resultSecret, "audit-result@example.invalid"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(env.server.Router())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	client := newMCPAPIKeyClient(t, ctx, ts.URL, key)

	queryResult, _ := callTool(t, ctx, client, "faucet_query", map[string]interface{}{"service": mcpRBACService, "table": "users", "filter": "name = '" + filterSecret + "'"})
	if queryResult.IsError {
		t.Fatal("authorized query was denied")
	}
	queryResult, queryText := callTool(t, ctx, client, "faucet_query", map[string]interface{}{"service": mcpRBACService, "table": "users"})
	if queryResult.IsError || !strings.Contains(queryText, resultSecret) {
		t.Fatalf("query result did not include the sentinel row: result=%+v text=%q", queryResult, queryText)
	}
	resourceResult, err := client.ReadResource(ctx, mcp.ReadResourceRequest{Params: mcp.ReadResourceParams{URI: "faucet://schema/" + mcpRBACService}})
	if err != nil || len(resourceResult.Contents) == 0 {
		t.Fatalf("authorized schema resource read failed: result=%+v err=%v", resourceResult, err)
	}
	if result, _ := callTool(t, ctx, client, "faucet_raw_sql", map[string]interface{}{"service": mcpRBACService, "sql": "SELECT '" + sqlSecret + "'"}); !result.IsError {
		t.Fatal("reader role unexpectedly passed the Raw SQL permission check")
	}
	if result, _ := callTool(t, ctx, client, "faucet_insert", map[string]interface{}{"service": mcpRBACService, "table": "users", "records": []interface{}{map[string]interface{}{"name": writeSecret, "email": "audit-write@example.invalid"}}}); !result.IsError {
		t.Fatal("reader role unexpectedly passed the write permission check")
	}

	logText := logs.String()
	for _, secret := range []string{rawKey, testJWTSecret, testPassword, filterSecret, resultSecret, sqlSecret, writeSecret, "audit-result@example.invalid", "audit-write@example.invalid"} {
		if strings.Contains(logText, secret) {
			t.Errorf("MCP logs disclosed sensitive input or result %q", secret)
		}
	}
	var allowedQuery, allowedSchema, deniedRawSQL, deniedInsert bool
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		var event map[string]interface{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event["event"] != "operation" {
			continue
		}
		for _, field := range []string{"request_id", "key_id", "role_id", "mcp_method", "tool_name", "service_name", "authorization_result", "rejection_reason", "duration_ms"} {
			if _, ok := event[field]; !ok {
				t.Errorf("operation audit log is missing %q: %s", field, line)
			}
		}
		if event["request_id"] == "" || event["key_id"] == float64(0) || event["role_id"] == float64(0) || (event["mcp_method"] != "tools/call" && event["mcp_method"] != "resources/read") || event["service_name"] != mcpRBACService {
			t.Errorf("operation audit log has incomplete request identity: %s", line)
		}
		switch event["tool_name"] {
		case "faucet_query":
			if event["authorization_result"] == "allowed" && event["outcome"] == "success" {
				allowedQuery = true
			}
		case "faucet_raw_sql":
			if event["authorization_result"] == "denied" && event["rejection_reason"] != "" {
				deniedRawSQL = true
			}
		case "faucet_insert":
			if event["authorization_result"] == "denied" && event["rejection_reason"] != "" {
				deniedInsert = true
			}
		}
		if event["mcp_method"] == "resources/read" && event["resource_name"] == "schema" && event["authorization_result"] == "allowed" && event["service_name"] == mcpRBACService {
			allowedSchema = true
		}
	}
	if !allowedQuery || !allowedSchema || !deniedRawSQL || !deniedInsert {
		t.Fatalf("missing allowed/denied MCP audit records: query=%v schema=%v raw_sql=%v insert=%v logs=%s", allowedQuery, allowedSchema, deniedRawSQL, deniedInsert, logText)
	}
}

func newMCPClientForSecurityTest(t *testing.T, ctx context.Context, baseURL, key, sessionID string) (*mcpClient.Client, *mcpTransport.StreamableHTTP) {
	t.Helper()
	options := []mcpTransport.StreamableHTTPCOption{mcpTransport.WithHTTPHeaders(map[string]string{"X-API-Key": key})}
	if sessionID != "" {
		options = append(options, mcpTransport.WithSession(sessionID))
	}
	transport, err := mcpTransport.NewStreamableHTTP(baseURL+"/mcp", options...)
	if err != nil {
		t.Fatal(err)
	}
	client := mcpClient.NewClient(transport)
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	request := mcp.InitializeRequest{}
	request.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	request.Params.ClientInfo = mcp.Implementation{Name: "security-test", Version: "1"}
	if _, err := client.Initialize(ctx, request); err != nil {
		t.Fatalf("MCP initialize: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, transport
}

func mcpInitializeBody() []byte {
	return mcpJSONRPC("initialize", 1, map[string]interface{}{
		"protocolVersion": "2025-03-26",
		"capabilities":    map[string]interface{}{},
		"clientInfo":      map[string]string{"name": "security-test", "version": "1"},
	})
}

func mcpJSONRPC(method string, id int, params interface{}) []byte {
	body, _ := json.Marshal(map[string]interface{}{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return body
}

func TestLegacyStreamThroughRouter(t *testing.T) {
	env := newTestEnv(t)
	key := createRoleWithKey(t, env, "stream", "faucet_stream_test_00000000000001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.server.ServeHTTP(w, r)
		if r.Method == "GET" {
			close(done)
		}
	}))
	defer srv.Close()
	client := &http.Client{Timeout: 2 * time.Second}
	initReq, err := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewReader(mcpInitializeBody()))
	if err != nil {
		t.Fatal(err)
	}
	initReq.Header.Set("X-API-Key", key)
	initReq.Header.Set("Content-Type", "application/json")
	initReq.Header.Set("Accept", "application/json, text/event-stream")
	initResp, err := client.Do(initReq)
	if err != nil {
		t.Fatal(err)
	}
	if initResp.StatusCode != http.StatusOK {
		initResp.Body.Close()
		t.Fatalf("initialize status = %d", initResp.StatusCode)
	}
	sessionID := initResp.Header.Get("Mcp-Session-Id")
	initResp.Body.Close()
	if sessionID == "" {
		t.Fatal("initialize response did not provide an MCP session ID")
	}
	call := func(method string) *http.Response {
		req, err := http.NewRequest(method, srv.URL+"/mcp", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-API-Key", key)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Mcp-Session-Id", sessionID)
		req.Header.Set("Mcp-Protocol-Version", "2025-03-26")
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			t.Fatal(res.StatusCode)
		}
		return res
	}
	stream := call("GET")
	defer stream.Body.Close()
	if stream.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal("missing SSE")
	}
	call("DELETE").Body.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("DELETE did not release listener")
	}
}
