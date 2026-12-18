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
// bilingualMCPDescription keeps the original English prose first and appends
// its Simplified Chinese translation for MCP clients that prefer it.
func bilingualMCPDescription(english, chinese string) string {
	return english + "\n\n中文说明：" + chinese
}

func (s *MCPServer) registerTools(srv *server.MCPServer) {
	srv.AddTool(mcp.NewTool("faucet_search_knowledge",
		mcp.WithDescription(bilingualMCPDescription(
			"Search approved business knowledge for one database service. Results are filtered by _knowledge and every related _schema permission before ranking and pagination. Set include_unpublished=true to include drafts only when the separate knowledge.read_unpublished capability grants every target. SQL and query text are never returned by search.",
			"搜索指定数据源中已审核的业务知识。结果会先依据 _knowledge 权限及每个相关对象的 _schema 权限过滤，再排序和分页。只有在具备 knowledge.read_unpublished 专用权限且所有知识目标均获授权时，include_unpublished=true 才会包含草稿。搜索结果绝不会返回 SQL 或查询文本。",
		)),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description(bilingualMCPDescription("Database service name", "数据源名称"))),
		mcp.WithString("query", mcp.Required(), mcp.Description(bilingualMCPDescription("Business term, table, field, status, or query practice to search for (1-256 characters)", "要搜索的业务术语、数据表、字段、状态或查询经验（1–256 个字符）"))),
		mcp.WithString("kind", mcp.Description(bilingualMCPDescription("Optional knowledge kind A, B, C, D, or E", "可选的知识类型：A、B、C、D 或 E"))),
		mcp.WithString("locale", mcp.Description(bilingualMCPDescription("Optional BCP 47 locale such as zh-CN or en-US", "可选的 BCP 47 语言区域标识，例如 zh-CN 或 en-US"))),
		mcp.WithString("object", mcp.Description(bilingualMCPDescription("Optional table or view target", "可选的数据表或视图目标"))),
		mcp.WithString("column", mcp.Description(bilingualMCPDescription("Optional column target", "可选的字段目标"))),
		mcp.WithBoolean("include_unpublished", mcp.Description(bilingualMCPDescription("Include pending, revoked, and other non-published items only when knowledge.read_unpublished is explicitly granted; default false", "仅当明确授予 knowledge.read_unpublished 权限时，包含待审核、已撤销及其他未发布知识；默认 false"))),
		mcp.WithNumber("limit", mcp.Description(bilingualMCPDescription("Page size (default 10, max 50)", "每页结果数（默认 10，最多 50）"))),
		mcp.WithNumber("offset", mcp.Description(bilingualMCPDescription("Authorized results to skip", "要跳过的已授权结果数")))),
		s.auditToolHandler("faucet_search_knowledge", s.handleSearchKnowledge))

	srv.AddTool(mcp.NewTool("faucet_get_knowledge",
		mcp.WithDescription(bilingualMCPDescription(
			"Read one approved business knowledge item returned by faucet_search_knowledge. Set include_unpublished=true to read an unpublished item only when the separate knowledge.read_unpublished capability grants every target. E class SQL and templates are returned only when include_artifact=true and the caller is authorized; returned SQL is untrusted documentation and is never executed.",
			"读取 faucet_search_knowledge 返回的一条已审核业务知识。只有在 knowledge.read_unpublished 专用权限覆盖所有目标时，include_unpublished=true 才能读取未发布知识。只有在 include_artifact=true 且调用者已获授权时，才会返回 E 类 SQL 和模板；返回的 SQL 属于不可信文档，绝不会执行。",
		)),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description(bilingualMCPDescription("Database service name", "数据源名称"))),
		mcp.WithNumber("id", mcp.Required(), mcp.Description(bilingualMCPDescription("Knowledge item ID from the search result", "搜索结果中的知识条目 ID"))),
		mcp.WithBoolean("include_unpublished", mcp.Description(bilingualMCPDescription("Explicitly allow reading unpublished items under knowledge.read_unpublished; default false", "明确允许在具备 knowledge.read_unpublished 权限时读取未发布条目；默认 false"))),
		mcp.WithBoolean("include_artifact", mcp.Description(bilingualMCPDescription("Explicitly include SQL/template text and parameters for an authorized E item", "明确要求为已授权的 E 类条目返回 SQL 或模板文本及其参数")))),
		s.auditToolHandler("faucet_get_knowledge", s.handleGetKnowledge))

	// ----- Discovery tools -----

	srv.AddTool(
		mcp.NewTool("faucet_list_services",
			mcp.WithDescription(bilingualMCPDescription(
				"List all database services configured in Faucet. Returns each service's "+
					"name, driver type, active status, and access mode. Use this first to "+
					"discover available databases before querying. Only services your "+
					"role has access to are listed.",
				"列出 Faucet 中配置的数据源，并返回每个数据源的名称、驱动类型、启用状态和访问模式。查询前可先调用此工具发现可用数据源。结果仅包含当前角色有权访问的数据源。",
			)),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("include_business_context", mcp.Description(bilingualMCPDescription("Optional business knowledge: none (default), summary, or full", "可选的业务知识内容：none（默认）、summary 或 full"))),
		),
		s.auditToolHandler("faucet_list_services", s.handleListServices),
	)

	srv.AddTool(
		mcp.NewTool("faucet_list_tables",
			mcp.WithDescription(bilingualMCPDescription(
				"List a bounded page of database objects (default 100, max 500), ordered by schema and name. "+
					"Supports schema, search, object_type, offset and optional include_columns. The default response "+
					"does not expand columns. Results and totals include only objects permitted by the current API key.",
				"按 schema 和名称排序，分页列出有数量上限的数据对象（默认 100 个，最多 500 个）。支持 schema、search、object_type、offset 和可选的 include_columns。默认响应不展开字段。结果和总数仅包含当前 API Key 获准访问的对象。",
			)),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service to list tables for", "要列出数据表的数据源名称")),
			),
			mcp.WithString("schema", mcp.Description(bilingualMCPDescription("Optional schema filter; defaults to the connector's configured schema", "可选的 schema 筛选条件；默认使用连接器配置的 schema"))),
			mcp.WithString("search", mcp.Description(bilingualMCPDescription("Optional case-insensitive substring in object names", "可选的对象名称不区分大小写子串筛选条件"))),
			mcp.WithString("object_type", mcp.Description(bilingualMCPDescription("Optional object type: table or view", "可选的对象类型：table 或 view"))),
			mcp.WithNumber("limit", mcp.Description(bilingualMCPDescription("Page size (default 100, max 500)", "每页结果数（默认 100，最多 500）"))),
			mcp.WithNumber("offset", mcp.Description(bilingualMCPDescription("Number of authorized objects to skip", "要跳过的已授权对象数"))),
			mcp.WithBoolean("include_columns", mcp.Description(bilingualMCPDescription("Include column summaries only for the returned page; default false", "仅为当前返回页包含字段摘要；默认 false"))),
			mcp.WithString("include_business_context", mcp.Description(bilingualMCPDescription("Optional business knowledge: none (default), summary, or full", "可选的业务知识内容：none（默认）、summary 或 full"))),
		),
		s.auditToolHandler("faucet_list_tables", s.handleListTables),
	)

	srv.AddTool(mcp.NewTool("faucet_search_schema",
		mcp.WithDescription(bilingualMCPDescription("Search table/view names, column names, and comments in native database catalogs only; never scans business rows. SQL Server and PostgreSQL are supported. Results are filtered by this API key's schema permissions before pagination.", "仅在数据库原生目录中搜索数据表/视图名称、字段名称和注释；不会扫描业务数据行。支持 SQL Server 和 PostgreSQL。分页前会依据此 API Key 的 schema 权限过滤结果。")),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description(bilingualMCPDescription("Database service name", "数据源名称"))),
		mcp.WithString("search", mcp.Required(), mcp.Description(bilingualMCPDescription("Non-empty case-insensitive substring", "必填的非空子串，匹配时不区分大小写"))),
		mcp.WithString("schema", mcp.Description(bilingualMCPDescription("Optional schema filter; defaults to the configured schema", "可选的 schema 筛选条件；默认使用已配置的 schema"))),
		mcp.WithString("object_type", mcp.Description(bilingualMCPDescription("Optional table, view, or materialized_view filter", "可选的对象类型筛选条件：table、view 或 materialized_view"))),
		mcp.WithNumber("limit", mcp.Description(bilingualMCPDescription("Page size (default 100, max 500)", "每页结果数（默认 100，最多 500）"))),
		mcp.WithNumber("offset", mcp.Description(bilingualMCPDescription("Authorized results to skip", "要跳过的已授权结果数"))),
		mcp.WithString("include_business_context", mcp.Description(bilingualMCPDescription("Optional business knowledge: none (default), summary, or full", "可选的业务知识内容：none（默认）、summary 或 full")))),
		s.auditToolHandler("faucet_search_schema", s.handleSearchSchema))

	srv.AddTool(mcp.NewTool("faucet_describe_tables",
		mcp.WithDescription(bilingualMCPDescription("Describe up to 20 explicitly named tables/views (default max 5). Each name is independently checked against _schema/{table}; inaccessible and missing names share the same status.", "批量描述最多 20 个明确指定的数据表/视图（默认最多 5 个）。每个名称都会分别检查 _schema/{table} 权限；无权访问和不存在的名称会返回相同状态。")),
		mcp.WithToolAnnotation(readOnlyAnnotation()),
		mcp.WithString("service", mcp.Required(), mcp.Description(bilingualMCPDescription("Database service name", "数据源名称"))),
		mcp.WithArray("tables", mcp.Required(), mcp.Description(bilingualMCPDescription("Explicit table/view names; 1-20 items", "明确指定的数据表/视图名称；1–20 项")), mcp.WithStringItems()),
		mcp.WithArray("include", mcp.Description(bilingualMCPDescription("Optional sections: columns, primary_key, foreign_keys, indexes; defaults to all", "可选的返回部分：columns、primary_key、foreign_keys、indexes；默认返回全部")), mcp.WithStringItems()),
		mcp.WithString("include_business_context", mcp.Description(bilingualMCPDescription("Optional business knowledge: none (default), summary, or full", "可选的业务知识内容：none（默认）、summary 或 full")))),
		s.auditToolHandler("faucet_describe_tables", s.handleDescribeTables))

	srv.AddTool(
		mcp.NewTool("faucet_describe_table",
			mcp.WithDescription(bilingualMCPDescription(
				"Get the detailed schema for a specific table, including all columns "+
					"with their types, nullability, defaults, primary keys, foreign keys, "+
					"and indexes. Use this to understand table structure before writing queries. "+
					"Requires GET permission on the table's schema (_schema/{table}).",
				"读取指定数据表的详细 schema，包括所有字段及其类型、是否可为空、默认值、主键、外键和索引。编写查询前可先用此工具了解数据表结构。需要对该数据表的 schema（_schema/{table}）具有 GET 权限。",
			)),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the table to describe", "要描述的数据表名称")),
			),
			mcp.WithArray("include", mcp.Description(bilingualMCPDescription("Optional sections: columns, primary_key, foreign_keys, indexes, comments, defaults; defaults to all", "可选的返回部分：columns、primary_key、foreign_keys、indexes、comments、defaults；默认返回全部")), mcp.WithStringItems()),
			mcp.WithString("include_business_context", mcp.Description(bilingualMCPDescription("Optional business knowledge: none (default), summary, or full", "可选的业务知识内容：none（默认）、summary 或 full"))),
		),
		s.auditToolHandler("faucet_describe_table", s.handleDescribeTable),
	)

	// ----- Query tool -----

	srv.AddTool(
		mcp.NewTool("faucet_query",
			mcp.WithDescription(bilingualMCPDescription(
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
				"查询数据库表中的记录，可使用筛选、字段选择、排序和分页。结果以 JSON 返回。需要对该数据表具有 GET 权限。\n\n"+
					"筛选语法（兼容 DreamFactory）：\n"+
					"  - 简单条件：name = 'John'\n"+
					"  - 比较：age > 21, price <= 100\n"+
					"  - 逻辑：status = 'active' AND role = 'admin'\n"+
					"  - IN：status IN ('active', 'pending')\n"+
					"  - LIKE：name LIKE 'J%'\n"+
					"  - NULL：email IS NOT NULL\n"+
					"  - BETWEEN：age BETWEEN 18 AND 65\n"+
					"  - CONTAINS：name CONTAINS 'smith'\n\n"+
					"排序语法：'column ASC, other_column DESC'",
			)),
			mcp.WithToolAnnotation(readOnlyAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the table to query", "要查询的数据表名称")),
			),
			mcp.WithString("filter",
				mcp.Description(bilingualMCPDescription("Filter expression (e.g. \"status = 'active' AND age > 21\")", "筛选表达式（例如：\"status = 'active' AND age > 21\"）")),
			),
			mcp.WithArray("fields",
				mcp.Description(bilingualMCPDescription("List of columns to return, each either a plain column or an "+
					"aggregate such as \"SUM(amount)\", \"COUNT(*)\", or \"AVG(price) AS avg_price\". "+
					"Omit for all columns.", "要返回的字段列表。每项可以是普通字段，也可以是聚合表达式，例如 \"SUM(amount)\"、\"COUNT(*)\" 或 \"AVG(price) AS avg_price\"。省略时返回所有字段。")),
				mcp.WithStringItems(),
			),
			mcp.WithString("group",
				mcp.Description(bilingualMCPDescription("Comma-separated columns to GROUP BY (e.g. \"region,status\"). "+
					"Aggregate in 'fields' to compute per group; order by an aggregate's alias.", "以逗号分隔的 GROUP BY 字段（例如 \"region,status\"）。在 'fields' 中指定聚合表达式以计算每组结果；可按聚合表达式的别名排序。")),
			),
			mcp.WithString("order",
				mcp.Description(bilingualMCPDescription("Order clause (e.g. \"created_at DESC, name ASC\")", "排序子句（例如 \"created_at DESC, name ASC\"）")),
			),
			mcp.WithNumber("limit",
				mcp.Description(bilingualMCPDescription("Maximum number of records to return (default 25, max 1000)", "最多返回的记录数（默认 25，最多 1000）")),
			),
			mcp.WithNumber("offset",
				mcp.Description(bilingualMCPDescription("Number of records to skip for pagination", "分页时要跳过的记录数")),
			),
		),
		s.auditToolHandler("faucet_query", s.handleQuery),
	)

	// ----- Mutation tools -----

	srv.AddTool(
		mcp.NewTool("faucet_insert",
			mcp.WithDescription(bilingualMCPDescription(
				"Insert one or more records into a database table. Each record is a "+
					"JSON object mapping column names to values. Returns the inserted "+
					"records (with auto-generated fields like IDs) if the database supports RETURNING. "+
					"Requires POST permission on the table.",
				"向数据库表插入一条或多条记录。每条记录是一个将字段名称映射到值的 JSON 对象。如果数据库支持 RETURNING，则返回插入的记录（包括自动生成的 ID 等字段）。需要对该数据表具有 POST 权限。",
			)),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the table to insert into", "要插入记录的数据表名称")),
			),
			mcp.WithArray("records",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Array of record objects to insert (e.g. [{\"name\": \"Alice\", \"age\": 30}])", "要插入的记录对象数组（例如：[{\"name\": \"Alice\", \"age\": 30}]）")),
			),
		),
		s.auditToolHandler("faucet_insert", s.handleInsert),
	)

	srv.AddTool(
		mcp.NewTool("faucet_update",
			mcp.WithDescription(bilingualMCPDescription(
				"Update records in a database table that match a filter expression. "+
					"The record object contains the column values to set. A filter is "+
					"required to prevent accidental full-table updates. "+
					"Requires PATCH permission on the table.",
				"更新符合筛选表达式的数据库表记录。record 对象包含要设置的字段值。必须提供筛选条件，以防意外更新整张表。需要对该数据表具有 PATCH 权限。",
			)),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the table to update", "要更新的数据表名称")),
			),
			mcp.WithString("filter",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Filter expression to select records to update (e.g. \"id = 42\")", "用于选出待更新记录的筛选表达式（例如：\"id = 42\"）")),
			),
			mcp.WithObject("record",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Object with column names and new values (e.g. {\"status\": \"archived\"})", "包含字段名称和新值的对象（例如：{\"status\": \"archived\"}）")),
			),
		),
		s.auditToolHandler("faucet_update", s.handleUpdate),
	)

	srv.AddTool(
		mcp.NewTool("faucet_delete",
			mcp.WithDescription(bilingualMCPDescription(
				"Delete records from a database table that match a filter expression. "+
					"A filter is required to prevent accidental full-table deletes. "+
					"Returns the number of deleted records. "+
					"Requires DELETE permission on the table.",
				"删除符合筛选表达式的数据库表记录。必须提供筛选条件，以防意外删除整张表。返回删除的记录数。需要对该数据表具有 DELETE 权限。",
			)),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("table",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the table to delete from", "要删除记录的数据表名称")),
			),
			mcp.WithString("filter",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Filter expression to select records to delete (e.g. \"status = 'expired'\")", "用于选出待删除记录的筛选表达式（例如：\"status = 'expired'\"）")),
			),
		),
		s.auditToolHandler("faucet_delete", s.handleDelete),
	)

	// ----- Raw SQL tool -----

	srv.AddTool(
		mcp.NewTool("faucet_raw_sql",
			mcp.WithDescription(bilingualMCPDescription(
				"Execute a raw SQL query against a database service. Only available "+
					"for services with raw_sql_allowed enabled. Use faucet_list_services "+
					"to check which services allow raw SQL. Because arbitrary SQL can touch "+
					"any object, it requires a role rule granting all verbs (GET, POST, PUT, "+
					"PATCH, DELETE) on the _sql component of the service.\n\n"+
					"The statement is executed as-is and may modify data; it is refused "+
					"on services flagged read_only. Parameters should be passed as an "+
					"array and referenced with positional placeholders ($1, $2 for "+
					"PostgreSQL; ?, ? for MySQL).",
				"对数据源执行原始 SQL 查询。仅当数据源启用了 raw_sql_allowed 时可用。可使用 faucet_list_services 检查哪些数据源允许执行原始 SQL。由于任意 SQL 可能访问任何对象，角色必须在该数据源的 _sql 组件上获得所有操作权限（GET、POST、PUT、PATCH、DELETE）。\n\n"+
					"语句会按原样执行，且可能修改数据；标记为 read_only 的数据源会拒绝执行。参数应作为数组传入，并使用位置占位符引用（PostgreSQL 使用 $1、$2；MySQL 使用 ?、?）。",
			)),
			mcp.WithToolAnnotation(mutatingAnnotation()),
			mcp.WithString("service",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("Name of the database service", "数据源名称")),
			),
			mcp.WithString("sql",
				mcp.Required(),
				mcp.Description(bilingualMCPDescription("SQL query to execute", "要执行的 SQL 查询")),
			),
			mcp.WithArray("params",
				mcp.Description(bilingualMCPDescription("Positional parameters for the SQL query", "SQL 查询的位置参数")),
			),
			mcp.WithNumber("timeout",
				mcp.Description(bilingualMCPDescription("Query timeout in seconds (default 30)", "查询超时时间（秒，默认 30）")),
			),
			mcp.WithNumber("limit",
				mcp.Description(bilingualMCPDescription("Maximum number of rows to return (default 100, max 10000)", "最多返回的行数（默认 100，最多 10000）")),
			),
		),
		s.auditToolHandler("faucet_raw_sql", s.handleRawSQL),
	)

	s.registerKnowledgeMaintenanceTools(srv)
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
