package mcp

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/faucetdb/faucet/internal/rbac"
	"github.com/faucetdb/faucet/internal/server/middleware"
)

type auditContextKey struct{}

type operationAudit struct {
	MCPMethod                  string
	ToolName                   string
	ResourceURI                string
	ResourceName               string
	ServiceName                string
	AuthorizationResult        string
	RejectionReason            string
	RejectionCategory          string
	ReturnedRows               int
	ReturnedBytes              int
	BudgetTruncated            bool
	FieldsOmitted              bool
	ObjectsAuthorized          int
	ObjectsFiltered            int
	AuthorizationChecks        int
	ServiceAuthChecks          int
	ObjectAuthChecks           int
	ObjectsDenied              int
	InvalidObjects             int
	PartialAuthorization       bool
	TruncationReason           string
	AuthorizationEventRecorded bool
}

func (s *MCPServer) auditToolHandler(name string, handler server.ToolHandlerFunc) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		audit := &operationAudit{
			MCPMethod:           "tools/call",
			ToolName:            name,
			ServiceName:         strings.TrimSpace(request.GetString("service", "")),
			AuthorizationResult: "not_checked",
		}
		ctx = context.WithValue(ctx, auditContextKey{}, audit)
		started := time.Now()
		result, err := handler(ctx, request)
		outcome := "success"
		if err != nil {
			outcome = "handler_error"
		} else if result != nil && result.IsError {
			outcome = "tool_error"
		}
		s.logOperation(ctx, audit, outcome, time.Since(started))
		return result, err
	}
}

func (s *MCPServer) auditResourceHandler(name string, handler server.ResourceHandlerFunc) server.ResourceHandlerFunc {
	return func(ctx context.Context, request mcp.ReadResourceRequest) ([]mcp.ResourceContents, error) {
		audit := &operationAudit{MCPMethod: "resources/read", ResourceURI: "faucet://" + name, ResourceName: name, AuthorizationResult: "not_checked"}
		ctx = context.WithValue(ctx, auditContextKey{}, audit)
		started := time.Now()
		contents, err := handler(ctx, request)
		outcome := "success"
		if err != nil {
			outcome = "handler_error"
		}
		s.logOperation(ctx, audit, outcome, time.Since(started))
		return contents, err
	}
}

func (s *MCPServer) logOperation(ctx context.Context, audit *operationAudit, outcome string, elapsed time.Duration) {
	if s.logger == nil {
		return
	}
	principal := rbac.PrincipalFromContext(ctx)
	keyID, roleID := int64(0), int64(0)
	if principal != nil {
		keyID, roleID = principal.KeyID, principal.RoleID
	}
	audit.PartialAuthorization = audit.ObjectsAuthorized > 0 && (audit.ObjectsDenied+audit.ObjectsFiltered+audit.InvalidObjects > 0)
	summary := audit.AuthorizationResult
	switch {
	case audit.PartialAuthorization:
		summary = "partial"
	case audit.ObjectsDenied+audit.ObjectsFiltered > 0:
		summary = "denied"
	case audit.InvalidObjects > 0:
		summary = "invalid"
	}
	if audit.RejectionCategory == "" {
		switch {
		case audit.InvalidObjects > 0:
			audit.RejectionCategory = "invalid_object"
		case audit.ObjectsFiltered > 0:
			audit.RejectionCategory = "catalog_filtered"
		}
	}
	s.logger.InfoContext(ctx, "mcp_audit",
		"event", "operation",
		"request_id", middleware.GetRequestID(ctx),
		"key_id", keyID,
		"role_id", roleID,
		"mcp_method", audit.MCPMethod,
		"tool_name", audit.ToolName,
		"resource_name", audit.ResourceName,
		"resource_uri", audit.ResourceURI,
		"service_name", auditService(audit.ServiceName),
		"authorization_result", audit.AuthorizationResult,
		"rejection_reason", audit.RejectionReason,
		"rejection_reason_category", audit.RejectionCategory,
		"outcome", outcome,
		"returned_rows", audit.ReturnedRows,
		"returned_bytes", audit.ReturnedBytes,
		"budget_truncated", audit.BudgetTruncated,
		"fields_omitted", audit.FieldsOmitted,
		"objects_authorized", audit.ObjectsAuthorized,
		"objects_filtered", audit.ObjectsFiltered,
		"authorization_checks", audit.AuthorizationChecks,
		"service_authorization_checks", audit.ServiceAuthChecks,
		"object_authorization_checks", audit.ObjectAuthChecks,
		"objects_denied", audit.ObjectsDenied,
		"partial_authorization", audit.PartialAuthorization,
		"invalid_objects", audit.InvalidObjects,
		"authorization_summary", summary,
		"truncation_reason_category", audit.TruncationReason,
		"duration_ms", float64(elapsed.Microseconds())/1000,
	)
}

func recordResultSummary(ctx context.Context, rows, bytes int, budgetTruncated, fieldsOmitted bool, reason string) {
	if audit, ok := ctx.Value(auditContextKey{}).(*operationAudit); ok {
		audit.ReturnedRows = rows
		audit.ReturnedBytes = bytes
		audit.BudgetTruncated = budgetTruncated
		audit.FieldsOmitted = fieldsOmitted
		switch {
		case reason == "row_limit" || reason == "response_byte_budget":
			audit.TruncationReason = reason
		case budgetTruncated:
			audit.TruncationReason = "response_budget"
		case fieldsOmitted:
			audit.TruncationReason = "field_omission"
		default:
			audit.TruncationReason = ""
		}
	}
}

func recordObjectFilterSummary(ctx context.Context, authorized, filtered int) {
	if audit, ok := ctx.Value(auditContextKey{}).(*operationAudit); ok {
		audit.ObjectsAuthorized += authorized
		audit.ObjectsFiltered += filtered
		audit.ObjectAuthChecks += authorized + filtered
		audit.AuthorizationChecks += authorized + filtered
	}
}

// recordAuthorization emits only identifiers and policy metadata. It never
// receives tool arguments, SQL, parameter values, result rows, or credentials.
func (s *MCPServer) recordAuthorization(ctx context.Context, serviceName, component string, verb int, err error) {
	audit, _ := ctx.Value(auditContextKey{}).(*operationAudit)
	objectScope := strings.HasPrefix(component, "_schema/") || strings.HasPrefix(component, "_table/")
	result, reason := "allowed", ""
	if err != nil {
		result = "denied"
		var denial *rbac.Denial
		if !errors.As(err, &denial) {
			reason = "authorization_check_failed"
		} else if objectScope {
			reason = "object_access_denied"
		} else {
			reason = "service_or_action_denied"
		}
	}
	if audit != nil {
		audit.AuthorizationChecks++
		if objectScope {
			audit.ObjectAuthChecks++
			if err == nil {
				audit.ObjectsAuthorized++
			} else {
				audit.ObjectsDenied++
			}
		} else {
			audit.ServiceAuthChecks++
		}
		if audit.AuthorizationResult == "not_checked" {
			audit.AuthorizationResult = result
			audit.RejectionReason = reason
		}
		if err != nil && audit.RejectionCategory == "" {
			if reason == "authorization_check_failed" {
				audit.RejectionCategory = reason
			} else if objectScope {
				audit.RejectionCategory = "object_access_denied"
			} else {
				audit.RejectionCategory = "service_or_action_denied"
			}
		}
		if serviceName != "" {
			audit.ServiceName = serviceName
		}
		if audit.AuthorizationEventRecorded {
			return
		}
		audit.AuthorizationEventRecorded = true
	}
	if s.logger == nil {
		return
	}
	principal := rbac.PrincipalFromContext(ctx)
	keyID, roleID := int64(0), int64(0)
	if principal != nil {
		keyID, roleID = principal.KeyID, principal.RoleID
	}
	method, name := "", ""
	if audit != nil {
		method, name = audit.MCPMethod, audit.ToolName
	}
	loggedComponent := component
	if objectScope {
		if strings.HasPrefix(component, "_schema/") {
			loggedComponent = "_schema"
		} else {
			loggedComponent = "_table"
		}
	}
	s.logger.InfoContext(ctx, "mcp_security",
		"event", "authorization",
		"request_id", middleware.GetRequestID(ctx),
		"key_id", keyID,
		"role_id", roleID,
		"mcp_method", method,
		"tool_name", name,
		"service_name", auditService(serviceName),
		"authorization_scope", map[bool]string{true: "object", false: "service_or_action"}[objectScope],
		"component", loggedComponent,
		"verb", rbac.VerbNames(verb),
		"authorization_result", result,
		"rejection_reason", reason,
	)
}

func (s *MCPServer) setPolicyDenial(ctx context.Context, reason string) {
	if audit, ok := ctx.Value(auditContextKey{}).(*operationAudit); ok {
		audit.AuthorizationResult = "denied"
		audit.RejectionReason = reason
		audit.RejectionCategory = reason
	}
}

func auditService(name string) string {
	if len(name) > 128 || strings.HasPrefix(strings.ToLower(name), "faucet_") {
		return "[redacted]"
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_-.", r) {
			return "[redacted]"
		}
	}
	return name
}
