package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

const mcpKnowledgeMaxItems = 100

var knowledgeMaintenancePermission = map[string]string{
	"faucet_create_knowledge":          "knowledge.create",
	"faucet_update_knowledge":          "knowledge.update",
	"faucet_validate_knowledge_import": "knowledge.import",
	"faucet_apply_knowledge_import":    "knowledge.import",
	"faucet_export_knowledge":          "knowledge.export",
	"faucet_review_knowledge":          "knowledge.publish",
	"faucet_revoke_knowledge":          "knowledge.revoke",
	"faucet_delete_knowledge":          "knowledge.delete",
	"faucet_list_knowledge_audit":      "knowledge.audit",
}

// filterKnowledgeMaintenanceTools resolves the current API key role for every
// list and call request. Legacy database rules never expose maintenance tools.
func (s *MCPServer) filterKnowledgeMaintenanceTools(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
	principal := rbac.PrincipalFromContext(ctx)
	if principal != nil && principal.IsAdmin {
		return tools
	}
	role, err := s.enforcer.Role(ctx, principal)
	if err != nil {
		filtered := tools[:0]
		for _, tool := range tools {
			if _, maintenance := knowledgeMaintenancePermission[tool.Name]; !maintenance {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	}
	filtered := tools[:0]
	for _, tool := range tools {
		permission, maintenance := knowledgeMaintenancePermission[tool.Name]
		if !maintenance || knowledgeMaintenanceToolAllowed(role.Access, permission) {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}

func knowledgeMaintenanceToolAllowed(access []model.RoleAccess, permission string) bool {
	if !roleHasKnowledgePermission(access, permission) {
		return false
	}
	if permission != "knowledge.create" && permission != "knowledge.update" && permission != "knowledge.import" {
		return true
	}
	for _, rule := range access {
		if rule.PermissionID == permission && rule.ServiceName != "" && rule.ServiceName != "*" && !strings.HasSuffix(rule.ServiceName, "*") && rbac.AllowedKnowledgeKeyNamespace(access, rule.ServiceName) {
			return true
		}
	}
	return false
}

func roleHasKnowledgePermission(access []model.RoleAccess, permission string) bool {
	for _, rule := range access {
		if rule.PermissionID != permission || rule.VerbMask != 0 || rule.ServiceName == "" || rule.ServiceName == "*" || strings.HasSuffix(rule.ServiceName, "*") {
			continue
		}
		component := strings.Trim(strings.TrimSpace(rule.Component), "/")
		if component == "" || component == "*" || component == "_knowledge" || strings.HasPrefix(component, "_knowledge/") {
			return true
		}
	}
	return false
}

func exchangeItemSchema() map[string]any {
	stringSchema := map[string]any{"type": "string"}
	targetSchema := map[string]any{"type": "object", "properties": map[string]any{
		"schema_name": stringSchema, "object_type": stringSchema, "object_name": stringSchema,
		"column_name": stringSchema, "role": stringSchema,
	}}
	return map[string]any{"type": "object", "properties": map[string]any{
		"key": stringSchema, "kind": stringSchema, "locale": stringSchema, "title": stringSchema,
		"description": stringSchema, "aliases": map[string]any{"type": "array", "items": stringSchema},
		"targets":     map[string]any{"type": "array", "items": targetSchema},
		"sensitivity": stringSchema, "admin_only": map[string]any{"type": "boolean"},
		"source": map[string]any{"type": "object"}, "payload_schema_version": stringSchema,
		"valid_from": stringSchema, "valid_to": stringSchema,
		"payload": map[string]any{"type": "object", "additionalProperties": true},
	}}
}

func exchangeFileSchema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"format":         map[string]any{"type": "string"},
		"schema_version": map[string]any{"type": "string"},
		"exported_at":    map[string]any{"type": "string"},
		"service": map[string]any{"type": "object", "properties": map[string]any{
			"name": map[string]any{"type": "string"}, "driver": map[string]any{"type": "string"},
			"schema_name": map[string]any{"type": "string"},
		}},
		"items": map[string]any{"type": "array", "items": exchangeItemSchema()},
	}}
}

var knowledgeParameterTranslations = map[string]string{
	"Exact Faucet database service name.":                                      "Faucet 数据源的精确名称。",
	"One business-knowledge exchange item.":                                    "一条业务知识交换格式的知识条目。",
	"Request immediate publication; requires the separate publish capability.": "请求立即发布；需要单独授予发布权限。",
	"Optional server-recorded review note.":                                    "可选的审核备注，由服务端记录。",
	"Stable knowledge item ID.":                                                "知识条目的稳定 ID。",
	"Expected current revision.":                                               "预期的当前 revision，用于并发保护。",
	"Complete replacement exchange item.":                                      "完整的替换知识条目，格式遵循知识交换 Schema。",
	"Faucet business-knowledge exchange file.":                                 "Faucet 业务知识交换文件。",
	"Token returned by validate_knowledge_import.":                             "validate_knowledge_import 返回的计划令牌。",
	"Digest returned by validate_knowledge_import.":                            "validate_knowledge_import 返回的文件摘要。",
	"Publish all applied items; requires publish permission.":                  "发布本次应用的所有条目；需要发布权限。",
	"Optional review note.":                                                    "可选的审核备注。",
	"Page size from 1 to 100; default 50.":                                     "分页大小，范围 1 到 100，默认 50。",
	"Number of authorized items to skip.":                                      "跳过的已授权条目数量。",
	"Optional knowledge kind A-E.":                                             "可选知识类型：A 到 E。",
	"Optional locale filter.":                                                  "可选语言区域筛选条件。",
	"Optional object filter.":                                                  "可选的数据对象筛选条件。",
	"Include retired items; default false.":                                    "包含已退役条目；默认 false。",
	"Stable item IDs to review.":                                               "需要审核的知识条目稳定 ID。",
	"Optional kind filter.":                                                    "可选的知识类型筛选条件。",
	"Optional lifecycle state filter.":                                         "可选的生命周期状态筛选条件。",
	"Optional review-status filter.":                                           "可选的审核状态筛选条件。",
	"Optional exact object filter.":                                            "可选的精确数据对象筛选条件。",
	"Optional text filter.":                                                    "可选的文本筛选条件。",
	"Page size from 1 to 200; default 100.":                                    "分页大小，范围 1 到 200，默认 100。",
	"Return entries before this audit ID.":                                     "返回此审计 ID 之前的记录。",
	"Optional operation filter.":                                               "可选的操作类型筛选条件。",
	"Optional natural-key filter.":                                             "可选的自然键筛选条件。",
}

func knowledgeParameterDescription(english string) mcp.PropertyOption {
	chinese := knowledgeParameterTranslations[english]
	if chinese == "" {
		chinese = "业务知识维护参数。"
	}
	return mcp.Description(bilingualMCPDescription(english, chinese))
}

func (s *MCPServer) registerKnowledgeMaintenanceTools(srv *server.MCPServer) {
	itemSchema := exchangeItemSchema()
	fileSchema := exchangeFileSchema()
	service := func() mcp.ToolOption {
		return mcp.WithString("service", mcp.Required(), knowledgeParameterDescription("Exact Faucet database service name."))
	}
	add := func(name, description, chinese string, options []mcp.ToolOption, handler func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)) {
		all := []mcp.ToolOption{mcp.WithDescription(bilingualMCPDescription(description, chinese)), mcp.WithToolAnnotation(mutatingAnnotation())}
		all = append(all, options...)
		srv.AddTool(mcp.NewTool(name, all...), s.auditToolHandler(name, handler))
	}
	add("faucet_create_knowledge", "Create one draft business-knowledge item. The server validates the exchange schema and records the authenticated actor.", "新增一条草稿业务知识。服务端会验证交换 Schema 并记录经认证的操作者。", []mcp.ToolOption{service(), mcp.WithObject("item", mcp.Required(), knowledgeParameterDescription("One business-knowledge exchange item."), mcp.Properties(itemSchema["properties"].(map[string]any))), mcp.WithBoolean("approve", knowledgeParameterDescription("Request immediate publication; requires the separate publish capability.")), mcp.WithString("review_note", knowledgeParameterDescription("Optional server-recorded review note."))}, s.handleCreateKnowledge)
	add("faucet_update_knowledge", "Update one existing item by stable ID and expected revision. A stale revision is rejected.", "根据稳定 ID 和预期 revision 更新一条知识；revision 过期时服务端会拒绝修改。", []mcp.ToolOption{service(), mcp.WithNumber("id", mcp.Required(), knowledgeParameterDescription("Stable knowledge item ID.")), mcp.WithNumber("revision", mcp.Required(), knowledgeParameterDescription("Expected current revision.")), mcp.WithObject("item", mcp.Required(), knowledgeParameterDescription("Complete replacement exchange item."), mcp.Properties(itemSchema["properties"].(map[string]any))), mcp.WithBoolean("approve", knowledgeParameterDescription("Request immediate publication; requires the separate publish capability.")), mcp.WithString("review_note", knowledgeParameterDescription("Optional server-recorded review note."))}, s.handleUpdateKnowledge)
	add("faucet_validate_knowledge_import", "Validate an exchange file and create a short-lived, actor-bound import plan. Supports files up to the existing 32 MiB import limit; large files should be split into batches.", "校验知识交换文件并创建短期、绑定操作者的导入计划。沿用 32 MiB 限制；较大的知识包应拆分为多个批次。", []mcp.ToolOption{service(), mcp.WithObject("file", mcp.Required(), knowledgeParameterDescription("Faucet business-knowledge exchange file."), mcp.Properties(fileSchema["properties"].(map[string]any)))}, s.handleValidateKnowledgeImport)
	add("faucet_apply_knowledge_import", "Apply one validated import plan atomically. The same API key and unchanged role assignment that created the plan must call this tool.", "以原子事务应用已校验的导入计划。调用者必须是创建计划的同一 API Key，且其角色分配未发生变化。", []mcp.ToolOption{service(), mcp.WithString("plan_token", mcp.Required(), knowledgeParameterDescription("Token returned by validate_knowledge_import.")), mcp.WithString("file_sha256", mcp.Required(), knowledgeParameterDescription("Digest returned by validate_knowledge_import.")), mcp.WithBoolean("approve", knowledgeParameterDescription("Publish all applied items; requires publish permission.")), mcp.WithString("review_note", knowledgeParameterDescription("Optional review note."))}, s.handleApplyKnowledgeImport)
	add("faucet_export_knowledge", "Export an authorized page in the existing Faucet knowledge exchange format. Use next_offset to fetch later pages.", "按授权范围分页导出 Faucet 知识交换文件；使用 next_offset 获取后续页面。", []mcp.ToolOption{service(), mcp.WithNumber("limit", knowledgeParameterDescription("Page size from 1 to 100; default 50.")), mcp.WithNumber("offset", knowledgeParameterDescription("Number of authorized items to skip.")), mcp.WithString("kind", knowledgeParameterDescription("Optional knowledge kind A-E.")), mcp.WithString("locale", knowledgeParameterDescription("Optional locale filter.")), mcp.WithString("target", knowledgeParameterDescription("Optional object filter.")), mcp.WithBoolean("include_retired", knowledgeParameterDescription("Include retired items; default false."))}, s.handleExportKnowledge)
	add("faucet_review_knowledge", "Preview and atomically publish selected knowledge items. Supply IDs or an explicit filter scope.", "预检并以原子事务审核发布选定知识。请提供 ID 或明确的筛选范围。", []mcp.ToolOption{service(), mcp.WithArray("ids", knowledgeParameterDescription("Stable item IDs to review."), mcp.WithIntegerItems(mcp.Min(1))), mcp.WithString("kind", knowledgeParameterDescription("Optional kind filter.")), mcp.WithString("state", knowledgeParameterDescription("Optional lifecycle state filter.")), mcp.WithString("review_status", knowledgeParameterDescription("Optional review-status filter.")), mcp.WithString("target_object", knowledgeParameterDescription("Optional exact object filter.")), mcp.WithString("q", knowledgeParameterDescription("Optional text filter."))}, s.handleReviewKnowledge)
	add("faucet_revoke_knowledge", "Preview and atomically revoke publication for selected items. Supply IDs or an explicit filter scope.", "预检并以原子事务撤销选定知识的发布状态。请提供 ID 或明确的筛选范围。", []mcp.ToolOption{service(), mcp.WithArray("ids", knowledgeParameterDescription("Stable item IDs to review."), mcp.WithIntegerItems(mcp.Min(1))), mcp.WithString("kind", knowledgeParameterDescription("Optional kind filter.")), mcp.WithString("state", knowledgeParameterDescription("Optional lifecycle state filter.")), mcp.WithString("review_status", knowledgeParameterDescription("Optional review-status filter.")), mcp.WithString("target_object", knowledgeParameterDescription("Optional exact object filter.")), mcp.WithString("q", knowledgeParameterDescription("Optional text filter."))}, s.handleRevokeKnowledge)
	add("faucet_delete_knowledge", "Retire one knowledge item using its stable ID and expected revision.", "使用知识条目的稳定 ID 和预期 revision 将其退役。", []mcp.ToolOption{service(), mcp.WithNumber("id", mcp.Required(), knowledgeParameterDescription("Stable knowledge item ID.")), mcp.WithNumber("revision", mcp.Required(), knowledgeParameterDescription("Expected current revision."))}, s.handleDeleteKnowledge)
	add("faucet_list_knowledge_audit", "List authorized knowledge-maintenance audit entries using a backward cursor.", "使用向前游标分页查看授权范围内的知识维护审计记录。", []mcp.ToolOption{service(), mcp.WithNumber("limit", knowledgeParameterDescription("Page size from 1 to 200; default 100.")), mcp.WithNumber("before_id", knowledgeParameterDescription("Return entries before this audit ID.")), mcp.WithString("operation", knowledgeParameterDescription("Optional operation filter.")), mcp.WithString("natural_key", knowledgeParameterDescription("Optional natural-key filter."))}, s.handleListKnowledgeAudit)
}

func (s *MCPServer) callKnowledgeHandler(ctx context.Context, method, service, suffix string, query url.Values, body []byte, id string) (*httptest.ResponseRecorder, error) {
	path := "/system/knowledge/service/" + url.PathEscape(service) + suffix
	if query != nil {
		path += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("serviceName", service)
	if id != "" {
		routeCtx.URLParams.Add("id", id)
	}
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))
	recorder := httptest.NewRecorder()
	switch {
	case suffix == "/items" && method == http.MethodPost:
		s.knowledge.Create(recorder, req)
	case suffix == "/items" && method == http.MethodGet:
		s.knowledge.List(recorder, req)
	case strings.HasPrefix(suffix, "/items/") && method == http.MethodPut:
		s.knowledge.Update(recorder, req)
	case strings.HasPrefix(suffix, "/items/") && method == http.MethodDelete:
		s.knowledge.Delete(recorder, req)
	case suffix == "/imports/validate" && method == http.MethodPost:
		s.knowledge.ImportPreview(recorder, req)
	case suffix == "/imports" && method == http.MethodPost:
		s.knowledge.ImportApply(recorder, req)
	case suffix == "/review/preview" && method == http.MethodPost:
		s.knowledge.ReviewPreview(recorder, req)
	case suffix == "/review" && method == http.MethodPost:
		s.knowledge.ReviewApply(recorder, req)
	case suffix == "/export" && method == http.MethodGet:
		s.knowledge.Export(recorder, req)
	case suffix == "/audit" && method == http.MethodGet:
		s.knowledge.Audit(recorder, req)
	default:
		return nil, fmt.Errorf("unsupported knowledge endpoint")
	}
	return recorder, nil
}

func (s *MCPServer) knowledgeResponse(recorder *httptest.ResponseRecorder) (*mcp.CallToolResult, error) {
	if recorder.Code < http.StatusOK || recorder.Code >= http.StatusMultipleChoices {
		var response struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &response)
		if response.Error == "" {
			response.Error = "Knowledge operation failed"
		}
		return toolError("%s (HTTP %d)", response.Error, recorder.Code)
	}
	if recorder.Body.Len() > mcpToolPayloadBudgetBytes {
		return toolError("Response exceeds the configured 1 MiB MCP budget; reduce the page size or split the import into smaller batches")
	}
	var data any
	if err := json.Unmarshal(recorder.Body.Bytes(), &data); err != nil {
		return toolError("Knowledge handler returned an invalid response")
	}
	return boundedJSONValue(data)
}

func (s *MCPServer) callKnowledge(ctx context.Context, request mcp.CallToolRequest, method, suffix string, query url.Values, body []byte, id string) (*mcp.CallToolResult, error) {
	service, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	if len(body) > knowledge.MaxImportBytes {
		return toolError("Request exceeds the existing %d-byte import limit; split it into smaller batches", knowledge.MaxImportBytes)
	}
	recorder, err := s.callKnowledgeHandler(ctx, method, service, suffix, query, body, id)
	if err != nil {
		return toolError("Knowledge operation failed")
	}
	return s.knowledgeResponse(recorder)
}

func (s *MCPServer) handleCreateKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	item := getObjectArg(request, "item")
	if item == nil {
		return toolError("item must be a business-knowledge object")
	}
	body, _ := json.Marshal(map[string]any{"item": item, "approve": optionalBool(request, "approve", false), "review_note": optionalString(request, "review_note")})
	return s.callKnowledge(ctx, request, http.MethodPost, "/items", nil, body, "")
}

func (s *MCPServer) handleUpdateKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id, err := knowledgeIDArgument(request)
	if err != nil || id <= 0 {
		return toolError("id must be a positive knowledge item ID")
	}
	revision := optionalInt(request, "revision", 0)
	item := getObjectArg(request, "item")
	if revision <= 0 || item == nil {
		return toolError("revision and item are required")
	}
	body, _ := json.Marshal(map[string]any{"item": item, "revision": revision, "approve": optionalBool(request, "approve", false), "review_note": optionalString(request, "review_note")})
	return s.callKnowledge(ctx, request, http.MethodPut, "/items/"+fmt.Sprint(id), nil, body, fmt.Sprint(id))
}

func (s *MCPServer) handleValidateKnowledgeImport(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	file := getObjectArg(request, "file")
	if file == nil {
		return toolError("file must be a Faucet knowledge exchange object")
	}
	body, _ := json.Marshal(file)
	query := url.Values{"_mcp_summary": []string{"true"}}
	return s.callKnowledge(ctx, request, http.MethodPost, "/imports/validate", query, body, "")
}

func (s *MCPServer) handleApplyKnowledgeImport(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	body, _ := json.Marshal(map[string]any{"plan_token": optionalString(request, "plan_token"), "file_sha256": optionalString(request, "file_sha256"), "approve": optionalBool(request, "approve", false), "review_note": optionalString(request, "review_note")})
	return s.callKnowledge(ctx, request, http.MethodPost, "/imports", nil, body, "")
}

func (s *MCPServer) handleExportKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	limit := clamp(optionalInt(request, "limit", 50), 1, mcpKnowledgeMaxItems)
	offset := max(0, optionalInt(request, "offset", 0))
	query := url.Values{"limit": []string{fmt.Sprint(limit)}, "offset": []string{fmt.Sprint(offset)}}
	for _, name := range []string{"kind", "locale", "target"} {
		if value := optionalString(request, name); value != "" {
			query.Set(name, value)
		}
	}
	if optionalBool(request, "include_retired", false) {
		query.Set("include_retired", "true")
	}
	recorder, err := s.callKnowledgeHandler(ctx, http.MethodGet, serviceName, "/export", query, nil, "")
	if err != nil {
		return toolError("Knowledge export failed")
	}
	if recorder.Code < http.StatusOK || recorder.Code >= http.StatusMultipleChoices {
		return s.knowledgeResponse(recorder)
	}
	var file knowledge.ExchangeFile
	if err := json.Unmarshal(recorder.Body.Bytes(), &file); err != nil {
		return toolError("Knowledge export returned an invalid exchange file")
	}
	response := map[string]any{"file": file, "limit": limit, "offset": offset, "has_more": recorder.Header().Get("X-Faucet-Knowledge-Has-More") == "true"}
	if total := recorder.Header().Get("X-Faucet-Knowledge-Total"); total != "" {
		response["total"] = parseHeaderInt(total)
	} else {
		response["total"] = nil
	}
	if response["has_more"] == true {
		response["next_offset"] = offset + len(file.Items)
	}
	return boundedJSON(response)
}

func parseHeaderInt(value string) int {
	var result int
	_, _ = fmt.Sscanf(value, "%d", &result)
	return result
}

func (s *MCPServer) handleReviewKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return s.reviewKnowledge(ctx, request, "approve")
}

func (s *MCPServer) handleRevokeKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return s.reviewKnowledge(ctx, request, "revoke")
}

func (s *MCPServer) reviewKnowledge(ctx context.Context, request mcp.CallToolRequest, action string) (*mcp.CallToolResult, error) {
	payload := map[string]any{"action": action}
	if ids := request.GetArguments()["ids"]; ids != nil {
		payload["ids"] = ids
	}
	for _, name := range []string{"kind", "state", "review_status", "target_object", "q"} {
		if value := optionalString(request, name); value != "" {
			payload[name] = value
		}
	}
	body, _ := json.Marshal(payload)
	preview, err := s.callKnowledgeHandler(ctx, http.MethodPost, optionalString(request, "service"), "/review/preview", nil, body, "")
	if err != nil {
		return toolError("Knowledge review preview failed")
	}
	if preview.Code < http.StatusOK || preview.Code >= http.StatusMultipleChoices {
		return s.knowledgeResponse(preview)
	}
	var plan struct {
		Token string `json:"plan_token"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &plan); err != nil || plan.Token == "" {
		return toolError("Knowledge review preview returned an invalid plan")
	}
	applyBody, _ := json.Marshal(map[string]string{"plan_token": plan.Token})
	apply, err := s.callKnowledgeHandler(ctx, http.MethodPost, optionalString(request, "service"), "/review", nil, applyBody, "")
	if err != nil {
		return toolError("Knowledge review apply failed")
	}
	if apply.Code < http.StatusOK || apply.Code >= http.StatusMultipleChoices {
		return s.knowledgeResponse(apply)
	}
	return s.knowledgeResponse(apply)
}

func (s *MCPServer) handleDeleteKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	id, err := knowledgeIDArgument(request)
	if err != nil || id <= 0 {
		return toolError("id must be a positive knowledge item ID")
	}
	revision := optionalInt(request, "revision", 0)
	if revision <= 0 {
		return toolError("revision is required")
	}
	query := url.Values{"revision": []string{fmt.Sprint(revision)}}
	return s.callKnowledge(ctx, request, http.MethodDelete, "/items/"+fmt.Sprint(id), query, nil, fmt.Sprint(id))
}

func (s *MCPServer) handleListKnowledgeAudit(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	query := url.Values{"limit": []string{fmt.Sprint(clamp(optionalInt(request, "limit", 100), 1, 200))}}
	for _, name := range []string{"before_id", "operation", "natural_key"} {
		if value := request.GetArguments()[name]; value != nil {
			query.Set(name, fmt.Sprint(value))
		}
	}
	return s.callKnowledge(ctx, request, http.MethodGet, "/audit", query, nil, "")
}
