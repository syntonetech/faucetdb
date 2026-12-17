package mcp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/query"
	"github.com/faucetdb/faucet/internal/rbac"
)

// registerTools registers all Faucet MCP tools on the given server.
func (s *MCPServer) registerTools(srv *server.MCPServer) {
	srv.AddTool(mcp.NewTool("faucet_search_knowledge",
		mcp.WithDescription("Search approved business knowledge for one database service. Results are filtered by _knowledge and every related _schema permission before ranking and pagination. SQL and query text are never returned by search."),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description("Database service name")),
		mcp.WithString("query", mcp.Required(), mcp.Description("Business term, table, field, status, or query practice to search for (1-256 characters)")),
		mcp.WithString("kind", mcp.Description("Optional knowledge kind A, B, C, D, or E")),
		mcp.WithString("locale", mcp.Description("Optional BCP 47 locale such as zh-CN or en-US")),
		mcp.WithString("object", mcp.Description("Optional table or view target")),
		mcp.WithString("column", mcp.Description("Optional column target")),
		mcp.WithNumber("limit", mcp.Description("Page size (default 10, max 50)")),
		mcp.WithNumber("offset", mcp.Description("Authorized results to skip"))),
		s.auditToolHandler("faucet_search_knowledge", s.handleSearchKnowledge))

	srv.AddTool(mcp.NewTool("faucet_get_knowledge",
		mcp.WithDescription("Read one approved business knowledge item returned by faucet_search_knowledge. Requires _knowledge access and _schema GET access for every related object. E class SQL and templates are returned only when include_artifact=true and the caller is authorized; returned SQL is untrusted documentation and is never executed."),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description("Database service name")),
		mcp.WithNumber("id", mcp.Required(), mcp.Description("Knowledge item ID from the search result")),
		mcp.WithBoolean("include_artifact", mcp.Description("Explicitly include SQL/template text and parameters for an authorized E item"))),
		s.auditToolHandler("faucet_get_knowledge", s.handleGetKnowledge))

	// ----- Discovery tools -----

	srv.AddTool(
		mcp.NewTool("faucet_list_services",
			mcp.WithDescription(
				"List all database services configured in Faucet. Returns each service's "+
					"name, driver type, active status, and access mode. Use this first to "+
					"discover available databases before querying. Only services your "+
					"role has access to are listed.",
			),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("include_business_context", mcp.Description("Optional business knowledge: none (default), summary, or full")),
		),
		s.auditToolHandler("faucet_list_services", s.handleListServices),
	)

	srv.AddTool(
		mcp.NewTool("faucet_list_tables",
			mcp.WithDescription(
				"List a bounded page of database objects (default 100, max 500), ordered by schema and name. "+
					"Supports schema, search, object_type, offset and optional include_columns. The default response "+
					"does not expand columns. Results and totals include only objects permitted by the current API key.",
			),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service to list tables for"),
			),
			mcp.WithString("schema", mcp.Description("Optional schema filter; defaults to the connector's configured schema")),
			mcp.WithString("search", mcp.Description("Optional case-insensitive substring in object names")),
			mcp.WithString("object_type", mcp.Description("Optional object type: table or view")),
			mcp.WithNumber("limit", mcp.Description("Page size (default 100, max 500)")),
			mcp.WithNumber("offset", mcp.Description("Number of authorized objects to skip")),
			mcp.WithBoolean("include_columns", mcp.Description("Include column summaries only for the returned page; default false")),
			mcp.WithString("include_business_context", mcp.Description("Optional business knowledge: none (default), summary, or full")),
		),
		s.auditToolHandler("faucet_list_tables", s.handleListTables),
	)

	srv.AddTool(mcp.NewTool("faucet_search_schema",
		mcp.WithDescription("Search table/view names, column names, and comments in native database catalogs only; never scans business rows. SQL Server and PostgreSQL are supported. Results are filtered by this API key's schema permissions before pagination."),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description("Database service name")),
		mcp.WithString("search", mcp.Required(), mcp.Description("Non-empty case-insensitive substring")),
		mcp.WithString("schema", mcp.Description("Optional schema filter; defaults to the configured schema")),
		mcp.WithString("object_type", mcp.Description("Optional table, view, or materialized_view filter")),
		mcp.WithNumber("limit", mcp.Description("Page size (default 100, max 500)")),
		mcp.WithNumber("offset", mcp.Description("Authorized results to skip")),
		mcp.WithString("include_business_context", mcp.Description("Optional business knowledge: none (default), summary, or full"))),
		s.auditToolHandler("faucet_search_schema", s.handleSearchSchema))

	srv.AddTool(mcp.NewTool("faucet_describe_tables",
		mcp.WithDescription("Describe up to 20 explicitly named tables/views (default max 5). Each name is independently checked against _schema/{table}; inaccessible and missing names share the same status."),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description("Database service name")),
		mcp.WithArray("tables", mcp.Required(), mcp.Description("Explicit table/view names; 1-20 items"), mcp.WithStringItems()),
		mcp.WithArray("include", mcp.Description("Optional sections: columns, primary_key, foreign_keys, indexes; defaults to all"), mcp.WithStringItems()),
		mcp.WithString("include_business_context", mcp.Description("Optional business knowledge: none (default), summary, or full"))),
		s.auditToolHandler("faucet_describe_tables", s.handleDescribeTables))

	srv.AddTool(
		mcp.NewTool("faucet_describe_table",
			mcp.WithDescription(
				"Get the detailed schema for a specific table, including all columns "+
					"with their types, nullability, defaults, primary keys, foreign keys, "+
					"and indexes. Use this to understand table structure before writing queries. "+
					"Requires GET permission on the table's schema (_schema/{table}).",
			),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description("Name of the table to describe"),
			),
			mcp.WithArray("include", mcp.Description("Optional sections: columns, primary_key, foreign_keys, indexes, comments, defaults; defaults to all"), mcp.WithStringItems()),
			mcp.WithString("include_business_context", mcp.Description("Optional business knowledge: none (default), summary, or full")),
		),
		s.auditToolHandler("faucet_describe_table", s.handleDescribeTable),
	)

	// ----- Query tool -----

	srv.AddTool(
		mcp.NewTool("faucet_query",
			mcp.WithDescription(
				"Query records from a database table with optional filtering, field "+
					"selection, ordering, and pagination. Returns results as JSON. "+
					"Requires GET permission on the table.\n\n"+
					"Filter syntax (DreamFactory-compatible):\n"+
					"  - Simple: name = 'John'\n"+
					"  - Comparison: age > 21, price <= 100\n"+
					"  - Logical: status = 'active' AND role = 'admin'\n"+
					"  - IN: status IN ('active', 'pending')\n"+
					"  - LIKE: name LIKE 'J%'\n"+
					"  - NULL: email IS NOT NULL\n"+
					"  - BETWEEN: age BETWEEN 18 AND 65\n"+
					"  - CONTAINS: name CONTAINS 'smith'\n\n"+
					"Order syntax: 'column ASC, other_column DESC'",
			),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description("Name of the table to query"),
			),
			mcp.WithString("filter",
				mcp.Description("Filter expression (e.g. \"status = 'active' AND age > 21\")"),
			),
			mcp.WithArray("fields",
				mcp.Description("List of columns to return, each either a plain column or an "+
					"aggregate such as \"SUM(amount)\", \"COUNT(*)\", or \"AVG(price) AS avg_price\". "+
					"Omit for all columns."),
				mcp.WithStringItems(),
			),
			mcp.WithString("group",
				mcp.Description("Comma-separated columns to GROUP BY (e.g. \"region,status\"). "+
					"Aggregate in 'fields' to compute per group; order by an aggregate's alias."),
			),
			mcp.WithString("order",
				mcp.Description("Order clause (e.g. \"created_at DESC, name ASC\")"),
			),
			mcp.WithNumber("limit",
				mcp.Description("Maximum number of records to return (default 25, max 1000)"),
			),
			mcp.WithNumber("offset",
				mcp.Description("Number of records to skip for pagination"),
			),
		),
		s.auditToolHandler("faucet_query", s.handleQuery),
	)

	// ----- Mutation tools -----

	srv.AddTool(
		mcp.NewTool("faucet_insert",
			mcp.WithDescription(
				"Insert one or more records into a database table. Each record is a "+
					"JSON object mapping column names to values. Returns the inserted "+
					"records (with auto-generated fields like IDs) if the database supports RETURNING. "+
					"Requires POST permission on the table.",
			),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description("Name of the table to insert into"),
			),
			mcp.WithArray("records",
				mcp.Required(),
				mcp.Description("Array of record objects to insert (e.g. [{\"name\": \"Alice\", \"age\": 30}])"),
			),
		),
		s.auditToolHandler("faucet_insert", s.handleInsert),
	)

	srv.AddTool(
		mcp.NewTool("faucet_update",
			mcp.WithDescription(
				"Update records in a database table that match a filter expression. "+
					"The record object contains the column values to set. A filter is "+
					"required to prevent accidental full-table updates. "+
					"Requires PATCH permission on the table.",
			),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description("Name of the table to update"),
			),
			mcp.WithString("filter",
				mcp.Required(),
				mcp.Description("Filter expression to select records to update (e.g. \"id = 42\")"),
			),
			mcp.WithObject("record",
				mcp.Required(),
				mcp.Description("Object with column names and new values (e.g. {\"status\": \"archived\"})"),
			),
		),
		s.auditToolHandler("faucet_update", s.handleUpdate),
	)

	srv.AddTool(
		mcp.NewTool("faucet_delete",
			mcp.WithDescription(
				"Delete records from a database table that match a filter expression. "+
					"A filter is required to prevent accidental full-table deletes. "+
					"Returns the number of deleted records. "+
					"Requires DELETE permission on the table.",
			),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description("Name of the table to delete from"),
			),
			mcp.WithString("filter",
				mcp.Required(),
				mcp.Description("Filter expression to select records to delete (e.g. \"status = 'expired'\")"),
			),
		),
		s.auditToolHandler("faucet_delete", s.handleDelete),
	)

	// ----- Raw SQL tool -----

	srv.AddTool(
		mcp.NewTool("faucet_raw_sql",
			mcp.WithDescription(
				"Execute a raw SQL query against a database service. Only available "+
					"for services with raw_sql_allowed enabled. Use faucet_list_services "+
					"to check which services allow raw SQL. Because arbitrary SQL can touch "+
					"any object, it requires a role rule granting all verbs (GET, POST, PUT, "+
					"PATCH, DELETE) on the _sql component of the service.\n\n"+
					"The statement is executed as-is and may modify data; it is refused "+
					"on services flagged read_only. Parameters should be passed as an "+
					"array and referenced with positional placeholders ($1, $2 for "+
					"PostgreSQL; ?, ? for MySQL).",
			),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description("Name of the database service"),
			),
			mcp.WithString("sql",
				mcp.Required(),
				mcp.Description("SQL query to execute"),
			),
			mcp.WithArray("params",
				mcp.Description("Positional parameters for the SQL query"),
			),
			mcp.WithNumber("timeout",
				mcp.Description("Query timeout in seconds (default 30)"),
			),
			mcp.WithNumber("limit",
				mcp.Description("Maximum number of rows to return (default 100, max 10000)"),
			),
		),
		s.auditToolHandler("faucet_raw_sql", s.handleRawSQL),
	)
}

// =========================================================================
// Tool handlers
// =========================================================================

// handleListServices returns the configured database services visible to
// the calling principal (admins see all; API keys see only the services
// their role grants access to).
func (s *MCPServer) handleListServices(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	services, err := s.visibleServices(ctx)
	if err != nil {
		if errors.Is(err, rbac.ErrForbidden) {
			return authorizationError(err), nil
		}
		return toolError("Failed to list services: %v", err)
	}

	type serviceInfo struct {
		Name            string           `json:"name"`
		Label           string           `json:"label,omitempty"`
		Driver          string           `json:"driver"`
		IsActive        bool             `json:"is_active"`
		ReadOnly        bool             `json:"read_only"`
		RawSQL          bool             `json:"raw_sql_allowed"`
		BusinessContext []map[string]any `json:"business_context,omitempty"`
	}
	contextMode, err := parseBusinessContextMode(request)
	if err != nil {
		return toolError("%v", err)
	}

	items := make([]serviceInfo, len(services))
	for i, svc := range services {
		items[i] = serviceInfo{
			Name:            svc.Name,
			Label:           svc.Label,
			Driver:          svc.Driver,
			IsActive:        svc.IsActive,
			ReadOnly:        svc.ReadOnly,
			RawSQL:          svc.RawSQL,
			BusinessContext: s.serviceBusinessContext(ctx, svc.Name, contextMode),
		}
	}
	if contextMode == "none" {
		return successJSON(items)
	}
	return boundedJSONValue(items)
}

// handleListTables returns all tables in a service with row counts and column summaries.
func (s *MCPServer) handleListTables(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}

	if denied := s.authorize(ctx, serviceName, "_table", model.VerbGet); denied != nil {
		return denied, nil
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	objects, err := listCatalogObjects(ctx, conn, optionalString(request, "schema"), optionalString(request, "search"), optionalString(request, "object_type"))
	if err != nil {
		return toolError("Failed to list database catalog: %v", err)
	}
	allowed, err := filterCatalogPermissions(ctx, s, serviceName, "_table/", objects)
	if err != nil {
		return toolError("Authorization check failed")
	}
	limit := clamp(optionalInt(request, "limit", 100), 1, 500)
	offset := max(0, optionalInt(request, "offset", 0))
	contextMode, err := parseBusinessContextMode(request)
	if err != nil {
		return toolError("%v", err)
	}
	return s.catalogPage(ctx, conn, serviceName, allowed, limit, offset, optionalBool(request, "include_columns", false), contextMode)
}

// catalogPage paginates only authorized objects. Both resources and tools
// must pass the same per-object authorization before expanding columns.
func (s *MCPServer) catalogPage(ctx context.Context, conn connector.Connector, serviceName string, allowed []connector.CatalogObject, limit, offset int, include bool, contextMode string) (*mcp.CallToolResult, error) {
	start, end, total := pageWindow(len(allowed), limit, offset)
	page := allowed[start:end]
	type item struct {
		Schema          string           `json:"schema"`
		Name            string           `json:"name"`
		Type            string           `json:"type"`
		Columns         []model.Column   `json:"columns,omitempty"`
		BusinessContext []map[string]any `json:"business_context,omitempty"`
	}
	items := make([]item, 0, len(page))

	for _, o := range page {
		it := item{Schema: o.Schema, Name: o.Name, Type: o.Type}
		// Column summaries use the same object-level schema permission as a
		// direct describe call. Listing permission alone must not reveal them.
		if include && s.authorize(ctx, serviceName, "_schema/"+o.Name, model.VerbGet) == nil {
			if t, e := conn.IntrospectTable(ctx, o.Name); e == nil {
				it.Columns = t.Columns
			}
		}
		if contextMode != "none" {
			it.BusinessContext = s.objectBusinessContext(ctx, serviceName, o.Name, "", contextMode)
		}
		items = append(items, it)
	}
	result := map[string]interface{}{"objects": items, "total": total, "limit": limit, "offset": start, "has_more": end < total}
	if end < total {
		result["next_offset"] = end
	}
	return boundedJSON(result)
}

func listCatalogObjects(ctx context.Context, conn connector.Connector, schemaName, search, objectType string) ([]connector.CatalogObject, error) {
	if reader, ok := conn.(connector.SchemaCatalog); ok {
		return reader.ListCatalog(ctx, schemaName, search, objectType)
	}
	schema, err := conn.IntrospectSchema(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]connector.CatalogObject, 0, len(schema.Tables)+len(schema.Views))
	for _, t := range schema.Tables {
		if (schemaName == "" || schemaName == t.Schema) && (search == "" || strings.Contains(strings.ToLower(t.Name), strings.ToLower(search))) && (objectType == "" || strings.EqualFold(objectType, "table")) {
			out = append(out, connector.CatalogObject{Schema: t.Schema, Name: t.Name, Type: "table"})
		}
	}
	for _, t := range schema.Views {
		if (schemaName == "" || schemaName == t.Schema) && (search == "" || strings.Contains(strings.ToLower(t.Name), strings.ToLower(search))) && (objectType == "" || strings.EqualFold(objectType, "view")) {
			out = append(out, connector.CatalogObject{Schema: t.Schema, Name: t.Name, Type: "view"})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Schema == out[j].Schema {
			return out[i].Name < out[j].Name
		}
		return out[i].Schema < out[j].Schema
	})
	return out, nil
}

func filterCatalogPermissions(ctx context.Context, s *MCPServer, service, prefix string, objects []connector.CatalogObject) ([]connector.CatalogObject, error) {
	p := rbac.PrincipalFromContext(ctx)
	if p == nil {
		return nil, rbac.ErrForbidden
	}
	if p.IsAdmin {
		recordObjectFilterSummary(ctx, len(objects), 0)
		return objects, nil
	}
	role, err := s.enforcer.Role(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]connector.CatalogObject, 0, len(objects))
	componentPrefix := strings.TrimSuffix(prefix, "/")
	for _, o := range objects {
		if query.ValidateIdentifier(o.Name) == nil && rbac.Allowed(role.Access, service, componentPrefix+"/"+o.Name, model.VerbGet) {
			out = append(out, o)
		}
	}
	recordObjectFilterSummary(ctx, len(out), len(objects)-len(out))
	return out, nil
}

func (s *MCPServer) handleSearchSchema(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	service, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	term, err := requireString(request, "search")
	if err != nil || strings.TrimSpace(term) == "" {
		return toolError("A non-empty search term is required")
	}
	if denied := s.authorize(ctx, service, "_schema", model.VerbGet); denied != nil {
		return denied, nil
	}
	conn, err := s.registry.GetContext(ctx, service)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, service, err))
	}
	reader, ok := conn.(connector.SchemaCatalog)
	if !ok {
		return toolError("Schema search is not supported by the %s connector; use faucet_list_tables and faucet_describe_table", conn.DriverName())
	}
	matches, err := reader.SearchCatalog(ctx, optionalString(request, "schema"), term, optionalString(request, "object_type"))
	if err != nil {
		return toolError("Failed to search schema metadata: %v", err)
	}
	objects := make([]connector.CatalogObject, len(matches))
	for i, m := range matches {
		objects[i] = m.CatalogObject
	}
	allowed, err := filterCatalogPermissions(ctx, s, service, "_schema/", objects)
	if err != nil {
		return toolError("Authorization check failed")
	}
	key := func(o connector.CatalogObject) string { return o.Schema + "\x00" + o.Name }
	allow := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		allow[key(o)] = true
	}
	filtered := make([]connector.SchemaMatch, 0)
	for _, m := range matches {
		if allow[key(m.CatalogObject)] {
			filtered = append(filtered, m)
		}
	}
	limit := clamp(optionalInt(request, "limit", 100), 1, 500)
	offset := max(0, optionalInt(request, "offset", 0))
	start, end, total := pageWindow(len(filtered), limit, offset)
	page := filtered[start:end]
	contextMode, err := parseBusinessContextMode(request)
	if err != nil {
		return toolError("%v", err)
	}
	if contextMode != "none" {
		for i := range page {
			page[i].BusinessContext = s.objectBusinessContext(ctx, service, page[i].Name, page[i].MatchedColumn, contextMode)
		}
	}
	result := map[string]interface{}{"matches": page, "total": total, "limit": limit, "offset": start, "has_more": end < total}
	if end < total {
		result["next_offset"] = end
	}
	return boundedJSON(result)
}

func pageWindow(total, limit, offset int) (int, int, int) {
	if total < 0 {
		total = 0
	}
	if limit < 1 {
		limit = 1
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	return offset, end, total
}

func (s *MCPServer) handleDescribeTables(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	service, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	names := optionalStringSlice(request, "tables")
	if len(names) == 0 || len(names) > 20 {
		return toolError("Provide between 1 and 20 explicit table names")
	}
	include := optionalStringSlice(request, "include")
	if len(include) > 0 {
		probe := &model.TableSchema{}
		if err := filterSchemaSections(probe, include); err != nil {
			return toolError("%v", err)
		}
	}
	type item struct {
		Name            string             `json:"table"`
		Status          string             `json:"status"`
		Schema          *model.TableSchema `json:"schema,omitempty"`
		BusinessContext []map[string]any   `json:"business_context,omitempty"`
	}
	contextMode, err := parseBusinessContextMode(request)
	if err != nil {
		return toolError("%v", err)
	}
	items := make([]item, len(names))
	permitted := make([]bool, len(names))
	canonicalNames := make([]string, len(names))
	hasPermitted := false
	for i, name := range names {
		items[i] = item{Name: name, Status: "not_found_or_forbidden"}
		canonical, denied := s.authorizeObject(ctx, service, name, "_schema/", model.VerbGet)
		if denied != nil {
			continue
		}
		permitted[i] = true
		canonicalNames[i] = canonical
		hasPermitted = true
	}
	if !hasPermitted {
		return boundedJSON(map[string]interface{}{"tables": items, "returned": len(items)})
	}
	conn, err := s.registry.GetContext(ctx, service)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, service, err))
	}
	for i, name := range names {
		if !permitted[i] {
			continue
		}
		table, e := conn.IntrospectTable(ctx, canonicalNames[i])
		if e != nil {
			continue
		}
		if err := filterSchemaSections(table, include); err != nil {
			continue
		}
		items[i] = item{Name: name, Status: "ok", Schema: table}
		if contextMode != "none" {
			items[i].BusinessContext = s.objectBusinessContext(ctx, service, canonicalNames[i], "", contextMode)
		}
	}
	return boundedJSON(map[string]interface{}{"tables": items, "returned": len(items)})
}

// handleDescribeTable returns detailed schema for a specific table.
func (s *MCPServer) handleDescribeTable(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	tableName, err := requireString(request, "table")
	if err != nil {
		return toolError("%v", err)
	}
	canonicalTable, denied := s.authorizeObject(ctx, serviceName, tableName, "_schema/", model.VerbGet)
	if denied != nil {
		return denied, nil
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	table, err := conn.IntrospectTable(ctx, canonicalTable)
	if err != nil {
		return toolError("Table is unavailable or not found")
	}

	sections := optionalStringSlice(request, "include")
	if err := filterSchemaSections(table, sections); err != nil {
		return toolError("%v", err)
	}
	contextMode, err := parseBusinessContextMode(request)
	if err != nil {
		return toolError("%v", err)
	}
	if contextMode != "none" {
		table.BusinessContext = s.objectBusinessContext(ctx, serviceName, canonicalTable, "", contextMode)
	}
	return boundedJSONValue(table)
}

func filterSchemaSections(table *model.TableSchema, sections []string) error {
	if len(sections) == 0 {
		return nil
	}
	valid := map[string]bool{"columns": true, "primary_key": true, "foreign_keys": true, "indexes": true, "comments": true, "defaults": true}
	keep := map[string]bool{}
	for _, v := range sections {
		if !valid[v] {
			return fmt.Errorf("unsupported schema section %q", v)
		}
		keep[v] = true
	}
	if !keep["columns"] {
		table.Columns = nil
	} else {
		for i := range table.Columns {
			if !keep["comments"] {
				table.Columns[i].Comment = ""
			}
			if !keep["defaults"] {
				table.Columns[i].Default = nil
			}
		}
	}
	if !keep["comments"] {
		table.Comment = ""
	}
	if !keep["primary_key"] {
		table.PrimaryKey = nil
	}
	if !keep["foreign_keys"] {
		table.ForeignKeys = nil
	}
	if !keep["indexes"] {
		table.Indexes = nil
	}
	return nil
}

// handleQuery queries records from a table.
func (s *MCPServer) handleQuery(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	tableName, err := requireString(request, "table")
	if err != nil {
		return toolError("%v", err)
	}
	canonicalTable, denied := s.authorizeObject(ctx, serviceName, tableName, "_table/", model.VerbGet)
	if denied != nil {
		return denied, nil
	}

	filterStr := optionalString(request, "filter")
	fields := optionalStringSlice(request, "fields")
	groupStr := optionalString(request, "group")
	orderStr := optionalString(request, "order")
	limit := clamp(optionalInt(request, "limit", 25), 1, 1000)
	offset := optionalInt(request, "offset", 0)
	if offset < 0 {
		offset = 0
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	// Parse the projection (plain columns and/or aggregates).
	var projection []query.SelectItem
	var defaultFields []string
	if len(fields) > 0 {
		projection, err = query.ParseProjection(strings.Join(fields, ","))
		if err != nil {
			tableSchema, _ := conn.IntrospectTable(ctx, canonicalTable)
			var colNames []string
			if tableSchema != nil {
				for _, c := range tableSchema.Columns {
					colNames = append(colNames, c.Name)
				}
			}
			return toolError("Invalid fields: %v\n\nAvailable columns: %v", err, colNames)
		}
	} else {
		meta, metaErr := conn.IntrospectTable(ctx, canonicalTable)
		if metaErr != nil {
			return toolError("Unable to safely determine the table projection")
		}
		for _, col := range meta.Columns {
			if !isBinaryDBType(strings.ToLower(col.Type)) {
				defaultFields = append(defaultFields, col.Name)
			}
		}
		if len(defaultFields) == 0 {
			return toolError("The table has no non-binary columns available for the default projection; specify fields explicitly")
		}
	}

	// Parse GROUP BY columns and validate aggregate/group consistency.
	var groupBy []string
	if groupStr != "" {
		groupBy, err = query.ParseGroupBy(groupStr)
		if err != nil {
			return toolError("Invalid group clause: %v\n\n"+
				"Group syntax: column[,column...]  (e.g. region,status)", err)
		}
	}
	if err := query.ValidateGroupedProjection(projection, groupBy); err != nil {
		return toolError("%v", err)
	}

	// Parse filter expression into parameterized SQL.
	var filterSQL string
	var filterParams []interface{}
	if filterStr != "" {
		phFunc := func(index int) string {
			return conn.ParameterPlaceholder(index)
		}
		parsed, err := query.ParseFilterQuoted(filterStr, phFunc, 1, conn.QuoteIdentifier)
		if err != nil {
			return toolError("Invalid filter expression: %v\n\n"+
				"Filter syntax: column op value\n"+
				"  Operators: =, !=, <, >, <=, >=, LIKE, IN, IS NULL, IS NOT NULL, BETWEEN, CONTAINS\n"+
				"  Logical: AND, OR, NOT\n"+
				"  Example: status = 'active' AND age > 21", err)
		}
		if parsed != nil {
			filterSQL = parsed.SQL
			filterParams = parsed.Params
		}
	}

	// Parse order clause.
	var orderSQL string
	if orderStr != "" {
		clauses, err := query.ParseOrderClause(orderStr)
		if err != nil {
			return toolError("Invalid order clause: %v\n\n"+
				"Order syntax: column [ASC|DESC], ...\n"+
				"  Example: created_at DESC, name ASC", err)
		}
		orderSQL = query.BuildOrderSQL(clauses, conn.QuoteIdentifier)
		orderSQL = strings.TrimPrefix(orderSQL, "ORDER BY ")
	}

	// Build and execute the query.
	selectReq := connector.SelectRequest{
		Table:      canonicalTable,
		Fields:     defaultFields,
		Projection: projection,
		Filter:     filterSQL,
		FilterArgs: filterParams,
		Order:      orderSQL,
		GroupBy:    groupBy,
		Limit:      limit + 1,
		Offset:     offset,
	}

	sqlStr, args, err := conn.BuildSelect(ctx, selectReq)
	if err != nil {
		return toolError("Failed to build query: %v", err)
	}

	db := conn.DB()
	rows, err := db.QueryxContext(ctx, sqlStr, args...)
	if err != nil {
		return toolError("Query execution failed: %v", err)
	}
	defer rows.Close()

	records := make([]map[string]interface{}, 0)
	stats := queryResultStats{}
	for rows.Next() {
		if len(records) >= limit {
			stats.Truncated = true
			stats.Reason = "row_limit"
			break
		}
		row, omitted, truncated, e := scanMCPRow(rows)
		if e != nil {
			return toolError("Failed to scan row: %v", e)
		}
		stats.OmittedFields = append(stats.OmittedFields, omitted...)
		stats.TruncatedFields = append(stats.TruncatedFields, truncated...)
		if !appendBudgetedRow(records, row, &stats) {
			break
		}
		records = append(records, row)
	}
	if err := rows.Err(); err != nil {
		return toolError("Row iteration error: %v", err)
	}

	result := map[string]interface{}{
		"records":          records,
		"count":            len(records),
		"returned_rows":    len(records),
		"limit":            limit,
		"offset":           offset,
		"truncated":        stats.Truncated,
		"omitted_fields":   uniqueStrings(stats.OmittedFields),
		"truncated_fields": uniqueStrings(stats.TruncatedFields),
		"returned_bytes":   stats.Bytes,
	}
	if stats.Reason != "" {
		result["truncation_reason"] = stats.Reason
	}
	addQueryPageState(result, offset, len(records), stats.Truncated)
	recordResultSummary(ctx, len(records), responseJSONSize(result), stats.Truncated, len(stats.OmittedFields) > 0 || len(stats.TruncatedFields) > 0, stats.Reason)

	return boundedJSON(result)
}

func addQueryPageState(result map[string]interface{}, offset, returnedRows int, more bool) {
	result["has_more"] = more
	if more {
		result["next_offset"] = offset + returnedRows
	}
}

// handleInsert inserts records into a table.
func (s *MCPServer) handleInsert(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	tableName, err := requireString(request, "table")
	if err != nil {
		return toolError("%v", err)
	}
	canonicalTable, denied := s.authorizeObject(ctx, serviceName, tableName, "_table/", model.VerbPost)
	if denied != nil {
		return denied, nil
	}

	svc, denied := s.writableService(ctx, serviceName, "Insert operations are not permitted.")
	if denied != nil {
		return denied, nil
	}

	records := getObjectSliceArg(request, "records")
	if len(records) == 0 {
		return toolError("No records provided. The 'records' parameter must be an array " +
			"of objects, e.g. [{\"name\": \"Alice\", \"age\": 30}]")
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	insertReq := connector.InsertRequest{
		Table:   canonicalTable,
		Records: records,
	}

	sqlStr, args, err := conn.BuildInsert(ctx, insertReq)
	if err != nil {
		return toolError("Failed to build insert: %v", err)
	}

	db := conn.DB()

	// SQL Server: when inserting explicit values into an IDENTITY column,
	// wrap the insert in a transaction with SET IDENTITY_INSERT ON/OFF.
	if conn.DriverName() == "mssql" {
		if needsIdentity := s.hasIdentityColumnInRecords(ctx, conn, canonicalTable, records); needsIdentity {
			return s.execMSSQLIdentityInsert(ctx, conn, svc.Schema, canonicalTable, sqlStr, args)
		}
	}

	if conn.SupportsReturning() {
		rows, err := db.QueryxContext(ctx, sqlStr, args...)
		if err != nil {
			return toolError("Insert failed: %v", err)
		}
		defer rows.Close()

		created := make([]map[string]interface{}, 0)
		for rows.Next() {
			row := make(map[string]interface{})
			if err := rows.MapScan(row); err != nil {
				return toolError("Failed to scan returned row: %v", err)
			}
			cleanMapValues(row)
			created = append(created, row)
		}
		if err := rows.Err(); err != nil {
			return toolError("Row iteration error: %v", err)
		}

		return successJSON(map[string]interface{}{
			"inserted": created,
			"count":    len(created),
		})
	}

	// Connectors without RETURNING.
	result, err := db.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return toolError("Insert failed: %v", err)
	}

	affected, _ := result.RowsAffected()
	return successJSON(map[string]interface{}{
		"count": affected,
	})
}

// handleUpdate updates records matching a filter.
func (s *MCPServer) handleUpdate(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	tableName, err := requireString(request, "table")
	if err != nil {
		return toolError("%v", err)
	}
	canonicalTable, denied := s.authorizeObject(ctx, serviceName, tableName, "_table/", model.VerbPatch)
	if denied != nil {
		return denied, nil
	}
	if _, denied := s.writableService(ctx, serviceName, "Update operations are not permitted."); denied != nil {
		return denied, nil
	}

	filterStr, err := requireString(request, "filter")
	if err != nil {
		return toolError("A filter is required for update operations to prevent " +
			"accidental full-table updates. Example: id = 42")
	}

	record := getObjectArg(request, "record")
	if len(record) == 0 {
		return toolError("No fields to update. The 'record' parameter must be an object " +
			"with column names and values, e.g. {\"status\": \"archived\"}")
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	// Parse filter with startIndex offset past the SET columns so that
	// indexed placeholders ($N, @pN) don't collide with SET placeholders.
	numSetCols := len(record)
	phFunc := func(index int) string {
		return conn.ParameterPlaceholder(index)
	}
	parsed, err := query.ParseFilterQuoted(filterStr, phFunc, numSetCols+1, conn.QuoteIdentifier)
	if err != nil {
		return toolError("Invalid filter expression: %v", err)
	}

	var filterSQL string
	var filterParams []interface{}
	if parsed != nil {
		filterSQL = parsed.SQL
		filterParams = parsed.Params
	}

	updateReq := connector.UpdateRequest{
		Table:      canonicalTable,
		Record:     record,
		Filter:     filterSQL,
		FilterArgs: filterParams,
	}

	sqlStr, args, err := conn.BuildUpdate(ctx, updateReq)
	if err != nil {
		return toolError("Failed to build update: %v", err)
	}

	db := conn.DB()

	if conn.SupportsReturning() {
		rows, err := db.QueryxContext(ctx, sqlStr, args...)
		if err != nil {
			return toolError("Update failed: %v", err)
		}
		defer rows.Close()

		updated := make([]map[string]interface{}, 0)
		for rows.Next() {
			row := make(map[string]interface{})
			if err := rows.MapScan(row); err != nil {
				return toolError("Failed to scan returned row: %v", err)
			}
			cleanMapValues(row)
			updated = append(updated, row)
		}
		if err := rows.Err(); err != nil {
			return toolError("Row iteration error: %v", err)
		}

		return successJSON(map[string]interface{}{
			"updated": updated,
			"count":   len(updated),
		})
	}

	result, err := db.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return toolError("Update failed: %v", err)
	}

	affected, _ := result.RowsAffected()
	return successJSON(map[string]interface{}{
		"count": affected,
	})
}

// handleDelete deletes records matching a filter.
func (s *MCPServer) handleDelete(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	tableName, err := requireString(request, "table")
	if err != nil {
		return toolError("%v", err)
	}
	canonicalTable, denied := s.authorizeObject(ctx, serviceName, tableName, "_table/", model.VerbDelete)
	if denied != nil {
		return denied, nil
	}
	if _, denied := s.writableService(ctx, serviceName, "Delete operations are not permitted."); denied != nil {
		return denied, nil
	}

	filterStr, err := requireString(request, "filter")
	if err != nil {
		return toolError("A filter is required for delete operations to prevent " +
			"accidental full-table deletes. Example: id = 42")
	}

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	// Parse filter.
	phFunc := func(index int) string {
		return conn.ParameterPlaceholder(index)
	}
	parsed, err := query.ParseFilterQuoted(filterStr, phFunc, 1, conn.QuoteIdentifier)
	if err != nil {
		return toolError("Invalid filter expression: %v", err)
	}

	var filterSQL string
	var filterParams []interface{}
	if parsed != nil {
		filterSQL = parsed.SQL
		filterParams = parsed.Params
	}

	deleteReq := connector.DeleteRequest{
		Table:      canonicalTable,
		Filter:     filterSQL,
		FilterArgs: filterParams,
	}

	sqlStr, args, err := conn.BuildDelete(ctx, deleteReq)
	if err != nil {
		return toolError("Failed to build delete: %v", err)
	}

	db := conn.DB()

	result, err := db.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return toolError("Delete failed: %v", err)
	}

	affected, _ := result.RowsAffected()
	return successJSON(map[string]interface{}{
		"deleted": affected,
	})
}

// handleRawSQL executes a raw SQL query against a service.
func (s *MCPServer) handleRawSQL(
	ctx context.Context,
	request mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {

	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	// Arbitrary SQL can read or modify anything in the service, so it needs
	// a rule granting every verb on the "_sql" component.
	if denied := s.authorize(ctx, serviceName, "_sql", model.VerbAll); denied != nil {
		return denied, nil
	}

	// Raw SQL cannot be proven read-only, so a read_only service refuses it
	// outright; the service must also have raw_sql_allowed enabled.
	svc, denied := s.writableService(ctx, serviceName, "Raw SQL is not permitted.")
	if denied != nil {
		return denied, nil
	}
	if !svc.RawSQL {
		s.setPolicyDenial(ctx, "raw_sql_disabled")
		return toolError("Raw SQL is not enabled for service %q. "+
			"Use the structured query tools (faucet_query, faucet_insert, etc.) instead, "+
			"or ask the administrator to enable raw_sql_allowed for this service.", serviceName)
	}

	sqlStr, err := requireString(request, "sql")
	if err != nil {
		return toolError("%v", err)
	}

	params := getAnySliceArg(request, "params")
	limit := clamp(optionalInt(request, "limit", 100), 1, 10000)

	conn, err := s.registry.GetContext(ctx, serviceName)
	if err != nil {
		return toolError("%s", s.serviceUnavailable(ctx, serviceName, err))
	}

	// Convert params to []interface{} for the query.
	var queryParams []interface{}
	if len(params) > 0 {
		queryParams = params
	}

	db := conn.DB()
	rows, err := db.QueryxContext(ctx, sqlStr, queryParams...)
	if err != nil {
		return toolError("SQL execution failed: %v", err)
	}
	defer rows.Close()

	records := make([]map[string]interface{}, 0)
	stats := queryResultStats{}
	rowCount := 0
	for rows.Next() {
		if rowCount >= limit {
			break
		}
		row, omitted, truncated, e := scanMCPRow(rows)
		if e != nil {
			return toolError("Failed to scan row: %v", e)
		}
		stats.OmittedFields = append(stats.OmittedFields, omitted...)
		stats.TruncatedFields = append(stats.TruncatedFields, truncated...)
		if !appendBudgetedRow(records, row, &stats) {
			break
		}
		records = append(records, row)
		rowCount++
	}
	if err := rows.Err(); err != nil {
		return toolError("Row iteration error: %v", err)
	}

	truncated := rowCount >= limit || stats.Truncated

	result := map[string]interface{}{
		"records":          records,
		"count":            len(records),
		"returned_rows":    len(records),
		"truncated":        truncated,
		"omitted_fields":   uniqueStrings(stats.OmittedFields),
		"truncated_fields": uniqueStrings(stats.TruncatedFields),
		"returned_bytes":   stats.Bytes,
	}
	if stats.Reason != "" {
		result["truncation_reason"] = stats.Reason
	} else if rowCount >= limit {
		stats.Reason = "row_limit"
		result["truncation_reason"] = stats.Reason
	}
	recordResultSummary(ctx, len(records), responseJSONSize(result), truncated, len(stats.OmittedFields) > 0 || len(stats.TruncatedFields) > 0, stats.Reason)
	if stats.Reason == "response_byte_budget" {
		result["message"] = "Results truncated by the response byte budget. Narrow the query or select fewer fields."
	} else if truncated {
		result["message"] = fmt.Sprintf(
			"Results truncated at %d rows. Increase the 'limit' parameter or add a WHERE clause to narrow results.",
			limit,
		)
	}

	return boundedJSON(result)
}

// hasIdentityColumnInRecords checks if any record contains a column that is
// an IDENTITY (auto-increment) column in the target SQL Server table.
func (s *MCPServer) hasIdentityColumnInRecords(ctx context.Context, conn connector.Connector, tableName string, records []map[string]interface{}) bool {
	table, err := conn.IntrospectTable(ctx, tableName)
	if err != nil {
		return false
	}
	identityCols := make(map[string]bool)
	for _, col := range table.Columns {
		if col.IsAutoIncrement {
			identityCols[strings.ToLower(col.Name)] = true
		}
	}
	if len(identityCols) == 0 {
		return false
	}
	for _, record := range records {
		for key := range record {
			if identityCols[strings.ToLower(key)] {
				return true
			}
		}
	}
	return false
}

// execMSSQLIdentityInsert wraps a SQL Server INSERT in a transaction with
// SET IDENTITY_INSERT ON/OFF so that explicit values can be inserted into
// IDENTITY columns.
func (s *MCPServer) execMSSQLIdentityInsert(ctx context.Context, conn connector.Connector, schema, tableName, sqlStr string, args []interface{}) (*mcp.CallToolResult, error) {
	if schema == "" {
		schema = "dbo"
	}
	qualifiedTable := conn.QuoteIdentifier(schema) + "." + conn.QuoteIdentifier(tableName)

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return toolError("Insert failed (begin transaction): %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "SET IDENTITY_INSERT "+qualifiedTable+" ON"); err != nil {
		return toolError("Insert failed (SET IDENTITY_INSERT ON): %v", err)
	}

	result, err := tx.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return toolError("Insert failed: %v", err)
	}

	// IDENTITY_INSERT OFF is automatic on transaction end, but be explicit.
	_, _ = tx.ExecContext(ctx, "SET IDENTITY_INSERT "+qualifiedTable+" OFF")

	if err := tx.Commit(); err != nil {
		return toolError("Insert failed (commit): %v", err)
	}

	affected, _ := result.RowsAffected()
	return successJSON(map[string]interface{}{
		"count": affected,
	})
}

// cleanMapValues converts []byte values from database scans into strings
// for clean JSON serialization.
func cleanMapValues(m map[string]interface{}) {
	for k, v := range m {
		if b, ok := v.([]byte); ok {
			m[k] = string(b)
		}
	}
}
