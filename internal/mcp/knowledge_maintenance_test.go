package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

type protocolResponse struct {
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func runMCPProtocol(t *testing.T, mcpServer *server.MCPServer, contextFunc func(context.Context) context.Context, requests ...map[string]any) []protocolResponse {
	t.Helper()
	handler := server.NewStreamableHTTPServer(mcpServer,
		server.WithStateLess(true),
		server.WithAllowedHosts("127.0.0.1"),
		server.WithHTTPContextFunc(func(ctx context.Context, _ *http.Request) context.Context { return contextFunc(ctx) }),
	)
	post := func(message map[string]any) protocolResponse {
		t.Helper()
		body, err := json.Marshal(message)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		if response.Code < http.StatusOK || response.Code >= http.StatusMultipleChoices {
			t.Fatalf("MCP HTTP status %d for %s: %s", response.Code, message["method"], response.Body.String())
		}
		if response.Body.Len() == 0 {
			return protocolResponse{}
		}
		contentType := response.Header().Get("Content-Type")
		payload := response.Body.Bytes()
		if strings.Contains(contentType, "text/event-stream") {
			for _, line := range strings.Split(response.Body.String(), "\n") {
				if strings.HasPrefix(line, "data: ") {
					payload = []byte(strings.TrimPrefix(line, "data: "))
				}
			}
		}
		var envelope protocolResponse
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decode MCP HTTP response %q: %v", response.Body.String(), err)
		}
		return envelope
	}
	if response := post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": mcp.LATEST_PROTOCOL_VERSION, "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "knowledge-test", "version": "1"},
	}}); len(response.Error) != 0 {
		t.Fatalf("initialize failed: %s", response.Error)
	}
	_ = post(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	responses := make([]protocolResponse, 0, len(requests))
	for i, request := range requests {
		request["jsonrpc"] = "2.0"
		request["id"] = i + 2
		responses = append(responses, post(request))
	}
	return responses
}

func TestKnowledgeMaintenanceMCPProtocolWorkflowAndDynamicVisibility(t *testing.T) {
	env := newRBACTestEnv(t)
	role := &model.Role{Name: "knowledge-maintainer", IsActive: true}
	if err := env.store.CreateRole(context.Background(), role); err != nil {
		t.Fatal(err)
	}
	createRule := model.RoleAccess{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.create"}
	readUnpublishedRule := model.RoleAccess{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.read_unpublished"}
	keyNamespaceRule := model.RoleAccess{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: rbac.KnowledgeKeyNamespacePermissionID}
	if err := env.store.SetRoleAccess(context.Background(), role.ID, []model.RoleAccess{createRule, keyNamespaceRule, readUnpublishedRule}); err != nil {
		t.Fatal(err)
	}
	secret := "faucet_knowledge_mcp_protocol_key_123456"
	key := &model.APIKey{KeyHash: config.HashAPIKey(secret), KeyPrefix: secret[:15], Label: "knowledge protocol test", RoleID: role.ID, IsActive: true}
	if err := env.store.CreateAPIKey(context.Background(), key); err != nil {
		t.Fatal(err)
	}
	serviceConfig, err := env.store.GetServiceByName(context.Background(), rbacTestService)
	if err != nil {
		t.Fatal(err)
	}
	apiContext := func(ctx context.Context) context.Context {
		return rbac.WithPrincipal(ctx, &rbac.Principal{Type: rbac.PrincipalAPIKey, KeyID: key.ID, RoleID: role.ID, ResolveCurrentAPIKey: true})
	}
	item := map[string]any{
		"key": "mcp-protocol-term", "kind": "A", "locale": "en-US", "title": "MCP protocol term",
		"description": "Synthetic MCP protocol test item", "targets": []any{}, "sensitivity": "internal",
		"source": map[string]any{"type": "manual"}, "payload_schema_version": "1.0.0",
		"payload": map[string]any{"system_name": "Synthetic", "chinese_name": "合成测试", "purpose": "Protocol workflow", "scope": "Test only", "naming_rules": []any{}, "query_cautions": []any{}},
	}
	requests := []map[string]any{
		{"method": "tools/list", "params": map[string]any{}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_create_knowledge", "arguments": map[string]any{"service": rbacTestService, "item": item}}},
	}
	responses := runMCPProtocol(t, env.srv.Server(), apiContext, requests...)
	if len(responses[0].Error) != 0 {
		t.Fatalf("tools/list failed: %s", responses[0].Error)
	}
	var listed struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(responses[0].Result, &listed); err != nil {
		t.Fatal(err)
	}
	visible := map[string]bool{}
	for _, tool := range listed.Tools {
		visible[tool.Name] = true
	}
	if !visible["faucet_create_knowledge"] || visible["faucet_review_knowledge"] || visible["faucet_delete_knowledge"] {
		t.Fatalf("create-only MCP tool visibility is wrong: %v", visible)
	}
	var create struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if len(responses[1].Error) != 0 {
		t.Fatalf("create call returned a JSON-RPC error: %s", responses[1].Error)
	}
	if err := json.Unmarshal(responses[1].Result, &create); err != nil {
		t.Fatal(err)
	}
	if create.IsError || len(create.Content) == 0 {
		t.Fatalf("create MCP call failed: %+v", create)
	}
	created, err := env.store.GetKnowledgeByKey(context.Background(), serviceConfig.ID, "mcp-protocol-term", "en-US")
	if err != nil {
		t.Fatalf("knowledge item was not persisted by MCP: %v", err)
	}
	if created.ReviewStatus != "needs_review" || created.ReviewerType != "" {
		t.Fatalf("new knowledge should remain unpublished without publish permission: %+v", created)
	}
	readResponses := runMCPProtocol(t, env.srv.Server(), apiContext,
		map[string]any{"method": "tools/call", "params": map[string]any{"name": "faucet_search_knowledge", "arguments": map[string]any{"service": rbacTestService, "query": "MCP protocol", "include_unpublished": true}}},
		map[string]any{"method": "tools/call", "params": map[string]any{"name": "faucet_get_knowledge", "arguments": map[string]any{"service": rbacTestService, "id": created.ID, "include_unpublished": true}}},
		map[string]any{"method": "tools/call", "params": map[string]any{"name": "faucet_review_knowledge", "arguments": map[string]any{"service": rbacTestService, "ids": []int64{created.ID}}}},
	)
	var unpublishedSearch struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if len(readResponses[0].Error) != 0 || json.Unmarshal(readResponses[0].Result, &unpublishedSearch) != nil || unpublishedSearch.IsError || len(unpublishedSearch.Content) == 0 || !strings.Contains(unpublishedSearch.Content[0].Text, "MCP protocol term") {
		t.Fatalf("authorized MCP unpublished search failed: %s", readResponses[0].Result)
	}
	var unpublishedGet struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if len(readResponses[1].Error) != 0 || json.Unmarshal(readResponses[1].Result, &unpublishedGet) != nil || unpublishedGet.IsError || len(unpublishedGet.Content) == 0 || !strings.Contains(unpublishedGet.Content[0].Text, "MCP protocol term") {
		t.Fatalf("authorized MCP unpublished get failed: %s", readResponses[1].Result)
	}
	if len(readResponses[2].Error) == 0 {
		t.Fatalf("direct call to a hidden review tool was not rejected by tools/call: %s", readResponses[2].Result)
	}

	importRule := model.RoleAccess{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.import"}
	if err := env.store.SetRoleAccess(context.Background(), role.ID, []model.RoleAccess{createRule, importRule, keyNamespaceRule, readUnpublishedRule}); err != nil {
		t.Fatal(err)
	}
	importItem := map[string]any{
		"key": "mcp-import-term", "kind": "A", "locale": "en-US", "title": "MCP import term",
		"description": "Synthetic import test item", "targets": []any{}, "sensitivity": "internal",
		"source": map[string]any{"type": "manual"}, "payload_schema_version": "1.0.0",
		"payload": map[string]any{"system_name": "Synthetic", "chinese_name": "合成测试", "purpose": "Import workflow", "scope": "Test only", "naming_rules": []any{}, "query_cautions": []any{}},
	}
	file := map[string]any{
		"format": "faucet.business-knowledge", "schema_version": "1.0.0", "exported_at": time.Now().UTC().Format(time.RFC3339Nano),
		"service": map[string]any{"name": serviceConfig.Name, "driver": serviceConfig.Driver, "schema_name": serviceConfig.Schema},
		"items":   []any{importItem},
	}
	importResponses := runMCPProtocol(t, env.srv.Server(), apiContext,
		map[string]any{"method": "tools/list", "params": map[string]any{}},
		map[string]any{"method": "tools/call", "params": map[string]any{"name": "faucet_validate_knowledge_import", "arguments": map[string]any{"service": rbacTestService, "file": file}}},
	)
	if err := json.Unmarshal(importResponses[0].Result, &listed); err != nil {
		t.Fatal(err)
	}
	visible = map[string]bool{}
	for _, tool := range listed.Tools {
		visible[tool.Name] = true
	}
	if !visible["faucet_validate_knowledge_import"] || visible["faucet_review_knowledge"] {
		t.Fatalf("editor import permissions were not reflected in the tool list: %v", visible)
	}
	var validateResult struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(importResponses[1].Result, &validateResult); err != nil {
		t.Fatal(err)
	}
	if validateResult.IsError || len(validateResult.Content) == 0 {
		t.Fatalf("validate import MCP call failed: %+v", validateResult)
	}
	var plan struct {
		PlanToken  string `json:"plan_token"`
		FileSHA256 string `json:"file_sha256"`
	}
	if err := json.Unmarshal([]byte(validateResult.Content[0].Text), &plan); err != nil || plan.PlanToken == "" || plan.FileSHA256 == "" {
		t.Fatalf("validate import response has no usable plan: text=%q err=%v", validateResult.Content[0].Text, err)
	}
	applyResult := runMCPProtocol(t, env.srv.Server(), apiContext, map[string]any{"method": "tools/call", "params": map[string]any{
		"name": "faucet_apply_knowledge_import", "arguments": map[string]any{"service": rbacTestService, "plan_token": plan.PlanToken, "file_sha256": plan.FileSHA256},
	}})[0]
	var apply struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(applyResult.Result, &apply); err != nil || apply.IsError {
		t.Fatalf("apply import MCP call failed: result=%s err=%v", applyResult.Result, err)
	}
	imported, err := env.store.GetKnowledgeByKey(context.Background(), serviceConfig.ID, "mcp-import-term", "en-US")
	if err != nil || imported.ReviewStatus != "needs_review" {
		t.Fatalf("MCP import did not persist an unpublished record: record=%+v err=%v", imported, err)
	}

	managerRules := []model.RoleAccess{
		createRule, importRule, keyNamespaceRule,
		{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.publish"},
		{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.revoke"},
		{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.delete"},
		{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.export"},
		{ServiceName: rbacTestService, Component: "_knowledge/*", PermissionID: "knowledge.audit"},
		readUnpublishedRule,
		{ServiceName: rbacTestService, Component: "_knowledge", VerbMask: model.VerbGet},
	}
	if err := env.store.SetRoleAccess(context.Background(), role.ID, managerRules); err != nil {
		t.Fatal(err)
	}
	managerRequests := []map[string]any{
		{"method": "tools/list", "params": map[string]any{}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_review_knowledge", "arguments": map[string]any{"service": rbacTestService, "ids": []int64{created.ID}}}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_export_knowledge", "arguments": map[string]any{"service": rbacTestService, "limit": 1}}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_list_knowledge_audit", "arguments": map[string]any{"service": rbacTestService, "limit": 20}}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_revoke_knowledge", "arguments": map[string]any{"service": rbacTestService, "ids": []int64{created.ID}}}},
		{"method": "tools/call", "params": map[string]any{"name": "faucet_delete_knowledge", "arguments": map[string]any{"service": rbacTestService, "id": imported.ID, "revision": imported.Revision}}},
	}
	managerResponses := runMCPProtocol(t, env.srv.Server(), apiContext, managerRequests...)
	if err := json.Unmarshal(managerResponses[0].Result, &listed); err != nil {
		t.Fatal(err)
	}
	visible = map[string]bool{}
	for _, tool := range listed.Tools {
		visible[tool.Name] = true
	}
	if !visible["faucet_review_knowledge"] {
		t.Fatalf("publish permission was not reflected in the next tools/list: %v", visible)
	}
	var review struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if len(managerResponses[1].Error) != 0 {
		t.Fatalf("review call returned a JSON-RPC error: %s", managerResponses[1].Error)
	}
	if err := json.Unmarshal(managerResponses[1].Result, &review); err != nil {
		t.Fatal(err)
	}
	if review.IsError || len(review.Content) == 0 {
		t.Fatalf("review MCP call failed: %+v", review)
	}
	for i, toolName := range []string{"faucet_export_knowledge", "faucet_list_knowledge_audit", "faucet_revoke_knowledge", "faucet_delete_knowledge"} {
		var result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if len(managerResponses[i+2].Error) != 0 || json.Unmarshal(managerResponses[i+2].Result, &result) != nil || result.IsError {
			t.Fatalf("%s MCP call failed: error=%s result=%s", toolName, managerResponses[i+2].Error, managerResponses[i+2].Result)
		}
		if len(result.Content) == 0 {
			t.Fatalf("%s returned no content", toolName)
		}
	}
	verified, err := env.store.GetKnowledgeByKey(context.Background(), serviceConfig.ID, "mcp-protocol-term", "en-US")
	if err != nil {
		t.Fatal(err)
	}
	if verified.ReviewStatus != "revoked" || verified.ReviewerType != "api_key" || verified.ReviewerAPIKeyID == nil || *verified.ReviewerAPIKeyID != key.ID {
		t.Fatalf("MCP review actor was not recorded from the API key: %+v", verified)
	}
	retired, err := env.store.GetKnowledgeByKey(context.Background(), serviceConfig.ID, "mcp-import-term", "en-US")
	if err != nil || retired.State != "retired" {
		t.Fatalf("MCP delete did not retire the imported record: record=%+v err=%v", retired, err)
	}

	if err := env.store.RevokeAPIKey(context.Background(), key.ID); err != nil {
		t.Fatal(err)
	}
	revoked := runMCPProtocol(t, env.srv.Server(), apiContext, map[string]any{"method": "tools/list", "params": map[string]any{}})[0]
	if err := json.Unmarshal(revoked.Result, &listed); err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if _, maintenance := knowledgeMaintenancePermission[tool.Name]; maintenance {
			t.Fatalf("revoked API key still sees maintenance tool %q", tool.Name)
		}
	}
}

func TestKnowledgeMaintenanceWriteToolsRequireServiceWideNamespaceGrant(t *testing.T) {
	namespace := model.RoleAccess{ServiceName: "erp", Component: "_knowledge/*", PermissionID: rbac.KnowledgeKeyNamespacePermissionID}
	for _, permission := range []string{"knowledge.create", "knowledge.update", "knowledge.import"} {
		write := model.RoleAccess{ServiceName: "erp", Component: "_knowledge/orders", PermissionID: permission}
		if knowledgeMaintenanceToolAllowed([]model.RoleAccess{write}, permission) {
			t.Errorf("%s tool was exposed without key-namespace permission", permission)
		}
		if !knowledgeMaintenanceToolAllowed([]model.RoleAccess{write, namespace}, permission) {
			t.Errorf("%s tool was hidden with an exact service-wide namespace grant", permission)
		}
		objectScopedNamespace := model.RoleAccess{ServiceName: "erp", Component: "_knowledge/orders", PermissionID: rbac.KnowledgeKeyNamespacePermissionID}
		if knowledgeMaintenanceToolAllowed([]model.RoleAccess{write, objectScopedNamespace}, permission) {
			t.Errorf("%s tool accepted an object-scoped namespace grant", permission)
		}
		wildcardNamespace := model.RoleAccess{ServiceName: "*", Component: "_knowledge/*", PermissionID: rbac.KnowledgeKeyNamespacePermissionID}
		if knowledgeMaintenanceToolAllowed([]model.RoleAccess{write, wildcardNamespace}, permission) {
			t.Errorf("%s tool accepted a wildcard service namespace grant", permission)
		}
	}
}

func TestLegacyDatabaseWildcardsDoNotExposeKnowledgeMaintenanceTools(t *testing.T) {
	env := newRBACTestEnv(t)
	tools := make([]mcp.Tool, 0, len(env.srv.Server().ListTools()))
	for _, entry := range env.srv.Server().ListTools() {
		tools = append(tools, entry.Tool)
	}
	filtered := env.srv.filterKnowledgeMaintenanceTools(env.ctxFor(t, "readonly"), tools)
	for _, tool := range filtered {
		if _, maintenance := knowledgeMaintenancePermission[tool.Name]; maintenance {
			t.Fatalf("legacy read wildcard exposed maintenance tool %q", tool.Name)
		}
	}
}

func TestTrustedStdioAdminCanMaintainKnowledgeWithoutAccountID(t *testing.T) {
	env := newRBACTestEnv(t)
	item := map[string]any{
		"key": "stdio-admin-term", "kind": "A", "locale": "en-US", "title": "Local administrator knowledge",
		"description": "Synthetic local stdio test", "targets": []any{}, "sensitivity": "internal",
		"source": map[string]any{"type": "manual"}, "payload_schema_version": "1.0.0",
		"payload": map[string]any{"system_name": "Synthetic", "chinese_name": "合成测试", "purpose": "stdio", "scope": "Test only", "naming_rules": []any{}, "query_cautions": []any{}},
	}
	body, err := json.Marshal(map[string]any{"item": item, "approve": true})
	if err != nil {
		t.Fatal(err)
	}
	response, err := env.srv.callKnowledgeHandler(stdioAdminContext(context.Background()), "POST", rbacTestService, "/items", nil, body, "")
	if err != nil || response.Code != 201 {
		t.Fatalf("trusted local admin create returned status %v, err=%v, body=%s", response.Code, err, response.Body.String())
	}
	serviceConfig, err := env.store.GetServiceByName(context.Background(), rbacTestService)
	if err != nil {
		t.Fatal(err)
	}
	created, err := env.store.GetKnowledgeByKey(context.Background(), serviceConfig.ID, "stdio-admin-term", "en-US")
	if err != nil {
		t.Fatal(err)
	}
	if created.ReviewStatus != "verified" || created.ReviewerType != "admin" || created.ReviewerAdminID != nil {
		t.Fatalf("stdio admin review metadata is incorrect: %+v", created)
	}
}
