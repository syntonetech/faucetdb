package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

// registerResources adds MCP resource definitions to the server. Resources
// provide read-only data that LLM clients can load into their context.
func (s *MCPServer) registerResources(srv *server.MCPServer) {

	// -------------------------------------------------------------------
	// faucet://services — list of all connected database services
	// -------------------------------------------------------------------
	srv.AddResource(
		mcp.NewResource(
			"faucet://services",
			"Connected Database Services",
			mcp.WithResourceDescription(
				"List of the database services configured in Faucet that the "+
					"caller's role has access to, including their driver type and "+
					"active status.",
			),
			mcp.WithMIMEType("application/json"),
		),
		s.auditResourceHandler("services", s.handleServicesResource),
	)

	// -------------------------------------------------------------------
	// Keep the original discovery URI. The SDK matches the entire URI and
	// its RFC 6570 {?a,b} matcher requires template order. A reserved
	// expansion after a literal '?' keeps the path separate in either order.
	handler := server.ResourceTemplateHandlerFunc(s.auditResourceHandler("schema", s.handleSchemaResource))
	for _, pattern := range []string{"faucet://schema/{service}", "faucet://schema/{service}?{+query}"} {
		srv.AddResourceTemplate(mcp.NewResourceTemplate(pattern, "Database Schema",
			mcp.WithTemplateDescription("Permission-filtered schema page. Query example: limit=100&offset=0&schema=dbo&include_columns=true. Encode each value separately."),
			mcp.WithTemplateMIMEType("application/json")), handler)
	}
}

// handleServicesResource returns a JSON list of the configured services the
// calling principal may access. It returns an error (wrapping
// rbac.ErrForbidden) when the caller is unauthenticated or has no usable role.
func (s *MCPServer) handleServicesResource(
	ctx context.Context,
	request mcp.ReadResourceRequest,
) ([]mcp.ResourceContents, error) {

	services, err := s.visibleServices(ctx)
	if err != nil {
		if errors.Is(err, rbac.ErrForbidden) {
			return nil, resourceAuthError(err)
		}
		return nil, errors.New("failed to list services")
	}

	type serviceInfo struct {
		Name     string `json:"name"`
		Label    string `json:"label,omitempty"`
		Driver   string `json:"driver"`
		IsActive bool   `json:"is_active"`
		ReadOnly bool   `json:"read_only"`
		RawSQL   bool   `json:"raw_sql_allowed"`
	}

	items := make([]serviceInfo, len(services))
	for i, svc := range services {
		items[i] = serviceInfo{
			Name:     svc.Name,
			Label:    svc.Label,
			Driver:   svc.Driver,
			IsActive: svc.IsActive,
			ReadOnly: svc.ReadOnly,
			RawSQL:   svc.RawSQL,
		}
	}

	b, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal services: %w", err)
	}

	return []mcp.ResourceContents{
		mcp.TextResourceContents{
			URI:      "faucet://services",
			MIMEType: "application/json",
			Text:     string(b),
		},
	}, nil
}

type schemaPageOptions struct {
	limit, offset int
	schema        string
	columns       bool
}

func parseSchemaPage(raw string) (schemaPageOptions, error) {
	opts := schemaPageOptions{limit: 100}
	q, err := url.ParseQuery(raw)
	invalid := errors.New("invalid schema page parameters")
	if err != nil || (raw != "" && len(q) != strings.Count(raw, "&")+1) {
		return opts, invalid
	}
	for key, values := range q {
		if len(values) != 1 || values[0] == "" || !utf8.ValidString(values[0]) || strings.ContainsAny(values[0], "\x00\r\n") {
			return opts, invalid
		}
		v := values[0]
		switch key {
		case "limit", "offset":
			n, e := strconv.Atoi(v)
			if e != nil {
				return opts, invalid
			}
			if key == "limit" {
				opts.limit = clamp(n, 1, 500)
			} else {
				opts.offset = max(0, n)
			}
		case "schema":
			opts.schema = v
		case "include_columns":
			if v != "true" && v != "false" {
				return opts, invalid
			}
			opts.columns = v == "true"
		default:
			return opts, invalid
		}
	}
	return opts, nil
}

// handleSchemaResource returns a bounded, authorized schema catalog page.
func (s *MCPServer) handleSchemaResource(
	ctx context.Context,
	request mcp.ReadResourceRequest,
) ([]mcp.ResourceContents, error) {

	// Extract service and page options from URI: "faucet://schema/{service}?limit=100&offset=0".
	uri := request.Params.URI
	u, parseErr := url.Parse(uri)
	if parseErr != nil || u.Scheme != "faucet" || u.Host != "schema" || u.User != nil || strings.Contains(uri, "#") || len(uri) > 4096 || !utf8.ValidString(u.Path) {
		return nil, errors.New("invalid schema URI")
	}
	serviceName := strings.TrimPrefix(u.Path, "/")
	if serviceName == "" || strings.ContainsAny(serviceName, "/\\\x00\r\n") {
		return nil, errors.New("invalid schema URI; expected faucet://schema/{service}")
	}

	opts, err := parseSchemaPage(u.RawQuery)
	if err != nil {
		return nil, err
	}
	err = s.enforcer.Authorize(ctx, rbac.PrincipalFromContext(ctx), serviceName, "_schema", model.VerbGet)
	s.recordAuthorization(ctx, serviceName, "_schema", model.VerbGet, err)
	if err != nil {
		return nil, resourceAuthError(err)
	}

	// A schema page reads metadata only. Pagination never grants row access
	// or changes the historical service and object schema checks.
	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		// Do not wrap err: the registry error names every connected service.
		return nil, errors.New(s.serviceUnavailable(ctx, serviceName, err))
	}

	objects, err := listCatalogObjects(ctx, conn, opts.schema, "", "")
	if err != nil {
		return nil, fmt.Errorf("failed to list schema catalog for %q", serviceName)
	}
	allowed, err := filterCatalogPermissions(ctx, s, serviceName, "_schema/", objects)
	if err != nil {
		return nil, errors.New("authorization check failed")
	}
	toolResult, err := s.catalogPage(ctx, conn, serviceName, allowed, opts.limit, opts.offset, opts.columns, "none")
	if err != nil {
		return nil, err
	}
	if toolResult.IsError || len(toolResult.Content) == 0 {
		recordResultSummary(ctx, 0, 0, true, false, "response_byte_budget")
		return nil, errors.New("schema page exceeds the configured response budget")
	}
	tc, ok := toolResult.Content[0].(mcp.TextContent)
	if !ok {
		return nil, fmt.Errorf("unexpected schema page encoding")
	}
	// The text is JSON-escaped again in the resource envelope. Check that
	// wire size too, and report the actual page after budget trimming.
	text := tc.Text
	var summary struct {
		Objects   []json.RawMessage `json:"objects"`
		Truncated bool              `json:"truncated"`
		Reason    string            `json:"truncation_reason"`
	}
	if err := json.Unmarshal([]byte(text), &summary); err != nil {
		return nil, err
	}
	content := mcp.TextResourceContents{URI: uri, MIMEType: "application/json", Text: text}
	encoded, err := json.Marshal(content)
	if err != nil {
		return nil, err
	}
	if len(encoded) > mcpToolPayloadBudgetBytes || (summary.Truncated && len(summary.Objects) == 0) {
		recordResultSummary(ctx, 0, 0, true, false, "response_byte_budget")
		return nil, errors.New("schema page exceeds the configured response budget; request fewer objects")
	}
	recordResultSummary(ctx, len(summary.Objects), len(text), summary.Truncated, false, summary.Reason)

	return []mcp.ResourceContents{content}, nil
}

// resourceAuthError converts an rbac error into the error returned to the
// MCP client for a resource read. Denials keep wrapping rbac.ErrForbidden so
// callers can detect them with errors.Is.
func resourceAuthError(err error) error {
	var denial *rbac.Denial
	if errors.As(err, &denial) {
		return fmt.Errorf("forbidden: %s: %w", denial.Reason, rbac.ErrForbidden)
	}
	return errors.New("authorization check failed")
}
