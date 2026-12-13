package mcp

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/rbac"
	"github.com/faucetdb/faucet/internal/server/middleware"
)

func TestAuditAggregatesObjectAuthorizationWithoutNames(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	s := &MCPServer{logger: logger}
	audit := &operationAudit{MCPMethod: "tools/call", ToolName: "faucet_describe_tables", AuthorizationResult: "not_checked"}
	ctx := context.WithValue(context.Background(), auditContextKey{}, audit)
	ctx = context.WithValue(ctx, middleware.RequestIDKey, "request-test")

	s.recordAuthorization(ctx, "erp", "_service", 1, nil)
	s.recordAuthorization(ctx, "erp", "_schema/privateCustomerTable", 1, &rbac.Denial{Reason: "sensitive object-specific denial"})
	s.recordAuthorization(ctx, "erp", "_schema/allowedTable", 1, nil)
	recordResultSummary(ctx, 3, 512, true, false, "")
	s.logOperation(ctx, audit, "success", 25*time.Millisecond)

	log := output.String()
	for _, expected := range []string{
		"authorization_checks=3", "service_authorization_checks=1", "object_authorization_checks=2",
		"objects_authorized=1", "objects_denied=1", "partial_authorization=true",
		"rejection_reason_category=object_access_denied", "truncation_reason_category=response_budget",
	} {
		if !strings.Contains(log, expected) {
			t.Errorf("audit log missing %q: %s", expected, log)
		}
	}
	for _, sensitive := range []string{"privateCustomerTable", "allowedTable", "sensitive object-specific denial"} {
		if strings.Contains(log, sensitive) {
			t.Errorf("audit log leaked object-specific value %q: %s", sensitive, log)
		}
	}
}
