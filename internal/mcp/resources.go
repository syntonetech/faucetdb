package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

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
	// faucet://schema/{service} — full schema for a service (template)
	// -------------------------------------------------------------------
	srv.AddResourceTemplate(
		mcp.NewResourceTemplate(
			"faucet://schema/{service}",
			"Database Schema",
			mcp.WithTemplateDescription(
				"A bounded page of schema catalog objects. Use faucet_describe_table or "+
					"faucet_describe_tables for detailed columns, keys and indexes. "+
					"Supports ?limit=100&offset=0&schema=...; pages are API-key permission filtered.",
			),
			mcp.WithTemplateMIMEType("application/json"),
		),
		server.ResourceTemplateHandlerFunc(s.auditResourceHandler("schema", s.handleSchemaResource)),
	)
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

// handleSchemaResource returns the full introspected schema for a service.
func (s *MCPServer) handleSchemaResource(
	ctx context.Context,
	request mcp.ReadResourceRequest,
) ([]mcp.ResourceContents, error) {

	// Extract service and page options from URI: "faucet://schema/{service}?limit=100&offset=0".
	uri := request.Params.URI
	u, parseErr := url.Parse(uri)
	if parseErr != nil || u.Scheme != "faucet" || u.Host != "schema" || u.User != nil {
		return nil, errors.New("invalid schema URI")
	}
	serviceName := strings.TrimPrefix(u.Path, "/")
	if serviceName == "" || strings.Contains(serviceName, "/") {
		return nil, errors.New("invalid schema URI; expected faucet://schema/{service}")
	}

	err := s.enforcer.Authorize(ctx, rbac.PrincipalFromContext(ctx), serviceName, "_schema", model.VerbGet)
	s.recordAuthorization(ctx, serviceName, "_schema", model.VerbGet, err)
	if err != nil {
		return nil, resourceAuthError(err)
	}

	conn, err := s.registry.Get(serviceName)
	if err != nil {
		return nil, errors.New(s.serviceUnavailable(ctx, serviceName))
	}

	schemaName := u.Query().Get("schema")
	objects, err := listCatalogObjects(ctx, conn, schemaName, "", "")
	if err != nil {
		return nil, fmt.Errorf("failed to list schema catalog for %q", serviceName)
	}
	allowed, err := filterCatalogPermissions(ctx, s, serviceName, "_schema/", objects)
	if err != nil {
		return nil, errors.New("authorization check failed")
	}
	limit := 100
	offset := 0
	if raw := u.Query().Get("limit"); raw != "" {
		if n, e := strconv.Atoi(raw); e == nil {
			limit = clamp(n, 1, 500)
		}
	}
	if raw := u.Query().Get("offset"); raw != "" {
		if n, e := strconv.Atoi(raw); e == nil && n > 0 {
			offset = n
		}
	}
	start, end, total := pageWindow(len(allowed), limit, offset)
	type object struct {
		Schema  string         `json:"schema"`
		Name    string         `json:"name"`
		Type    string         `json:"type"`
		Columns []model.Column `json:"columns,omitempty"`
	}
	page := make([]object, 0, end-start)
	includeColumns := u.Query().Get("include_columns") == "true"
	for _, o := range allowed[start:end] {
		item := object{Schema: o.Schema, Name: o.Name, Type: o.Type}
		if includeColumns {
			// Authorize before touching the object's metadata. The catalog page has
			// already been filtered, but detailed reads use the same per-object gate
			// as faucet_describe_table.
			if s.authorize(ctx, serviceName, "_schema/"+o.Name, model.VerbGet) == nil {
				if t, e := conn.IntrospectTable(ctx, o.Name); e == nil {
					item.Columns = t.Columns
				}
			}
		}
		page = append(page, item)
	}
	result := map[string]interface{}{"objects": page, "total": total, "limit": limit, "offset": start, "has_more": end < total}
	if end < total {
		result["next_offset"] = end
	}
	toolResult, err := boundedJSON(result)
	if err != nil {
		return nil, err
	}
	if toolResult.IsError || len(toolResult.Content) == 0 {
		return nil, errors.New("schema page exceeds the configured response budget")
	}
	tc, ok := toolResult.Content[0].(mcp.TextContent)
	if !ok {
		return nil, fmt.Errorf("unexpected schema page encoding")
	}
	if len(tc.Text) > mcpToolPayloadBudgetBytes {
		return nil, errors.New("schema page exceeds the configured response budget")
	}
	text := tc.Text
	recordResultSummary(ctx, len(page), len(text), false, false, "")

	return []mcp.ResourceContents{
		mcp.TextResourceContents{
			URI:      uri,
			MIMEType: "application/json",
			Text:     text,
		},
	}, nil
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
