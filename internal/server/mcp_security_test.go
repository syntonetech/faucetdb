package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
