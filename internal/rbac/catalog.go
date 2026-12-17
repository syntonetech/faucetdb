package rbac

// Permission Catalog is a business-facing description of the existing RBAC
// vocabulary. It does not participate in authorization: every grant below is
// still evaluated by the unchanged component and verb matcher in rbac.go.
// Keeping this catalog in code avoids introducing database state that could
// accidentally grant permissions when catalog metadata is missing.

type CatalogRule struct {
	Component string `json:"component"`
	VerbMask  int    `json:"verb_mask"`
}

type PermissionDefinition struct {
	ID            string        `json:"id"`
	NameZH        string        `json:"name_zh"`
	NameEN        string        `json:"name_en"`
	DescriptionZH string        `json:"description_zh"`
	DescriptionEN string        `json:"description_en"`
	Category      string        `json:"category"`
	ServiceScope  string        `json:"service_scope"`
	Operations    []string      `json:"operations"`
	Rules         []CatalogRule `json:"rules"`
	Grantable     bool          `json:"grantable"`
	Derived       bool          `json:"derived"`
	MCPTools      []string      `json:"mcp_tools"`
	Risk          string        `json:"risk,omitempty"`
}

// PermissionCatalog returns a fresh copy so callers cannot mutate the shared
// definitions. Rule mappings are deliberately collection-scoped and retain
// separate listing/object checks; no catalog permission becomes a global `*`
// component rule.
func PermissionCatalog() []PermissionDefinition {
	items := []PermissionDefinition{
		{
			ID: "datasource.info", NameZH: "查看数据源信息", NameEN: "View data-source information",
			DescriptionZH: "服务列表可见性由该数据源上的任意 RBAC 规则派生，不存在独立的只读信息授权。",
			DescriptionEN: "Service visibility is derived from any RBAC rule on that data source; the current model has no separate information-only grant.",
			Category:      "datasource", ServiceScope: "one exact data source", Operations: []string{"derived visibility"},
			Rules: []CatalogRule{}, Grantable: false, Derived: true, MCPTools: []string{"faucet_list_services"},
		},
		{
			ID: "schema.read", NameZH: "查看数据库结构", NameEN: "Read database structure",
			DescriptionZH: "允许列出结构并读取数据表结构；对象规则只覆盖所选数据源内一个对象路径段。",
			DescriptionEN: "Allows schema listing and table descriptions. The object rule covers one object path segment within the selected data source.",
			Category:      "structure", ServiceScope: "one exact data source", Operations: []string{"GET"},
			Rules: []CatalogRule{{Component: "_schema", VerbMask: 1}, {Component: "_schema/*", VerbMask: 1}}, Grantable: true,
			MCPTools: []string{"faucet_search_schema", "faucet_describe_tables", "faucet_describe_table"},
		},
		{
			ID: "data.read", NameZH: "查询数据", NameEN: "Query data",
			DescriptionZH: "允许列出获准的数据对象并通过结构化查询读取记录。",
			DescriptionEN: "Allows listing permitted objects and reading records through structured queries.",
			Category:      "query", ServiceScope: "one exact data source", Operations: []string{"GET"},
			Rules: []CatalogRule{{Component: "_table", VerbMask: 1}, {Component: "_table/*", VerbMask: 1}}, Grantable: true,
			MCPTools: []string{"faucet_list_tables", "faucet_query"},
		},
		{
			ID: "knowledge.read", NameZH: "查看已审核业务知识", NameEN: "Read approved business knowledge",
			DescriptionZH: "在所选数据源中搜索或读取已审核知识。每个知识目标仍须分别通过 _knowledge/{对象} 和 _schema/{对象} 授权。",
			DescriptionEN: "Searches or reads approved knowledge for this data source. Each target still requires separate _knowledge/{object} and _schema/{object} authorization.",
			Category:      "knowledge", ServiceScope: "one exact data source", Operations: []string{"GET"},
			Rules: []CatalogRule{{Component: "_knowledge", VerbMask: 1}, {Component: "_knowledge/*", VerbMask: 1}, {Component: "_schema/*", VerbMask: 1}}, Grantable: true,
			MCPTools: []string{"faucet_search_knowledge", "faucet_get_knowledge"},
		},
		{
			ID: "data.insert", NameZH: "新增数据", NameEN: "Insert data",
			DescriptionZH: "允许向所选数据源的任意单个表路径插入记录。",
			DescriptionEN: "Allows inserting records into tables in the selected data source.",
			Category:      "write", ServiceScope: "one exact data source", Operations: []string{"POST"},
			Rules: []CatalogRule{{Component: "_table/*", VerbMask: 2}}, Grantable: true, MCPTools: []string{"faucet_insert"},
		},
		{
			ID: "data.update", NameZH: "修改数据", NameEN: "Update data",
			DescriptionZH: "允许替换或更新所选数据源中的记录。",
			DescriptionEN: "Allows replacing or updating records in the selected data source.",
			Category:      "write", ServiceScope: "one exact data source", Operations: []string{"PUT", "PATCH"},
			Rules: []CatalogRule{{Component: "_table/*", VerbMask: 12}}, Grantable: true, MCPTools: []string{"faucet_update"},
		},
		{
			ID: "data.delete", NameZH: "删除数据", NameEN: "Delete data",
			DescriptionZH: "允许删除所选数据源中的记录。",
			DescriptionEN: "Allows deleting records in the selected data source.",
			Category:      "write", ServiceScope: "one exact data source", Operations: []string{"DELETE"},
			Rules: []CatalogRule{{Component: "_table/*", VerbMask: 16}}, Grantable: true, MCPTools: []string{"faucet_delete"},
		},
		{
			ID: "schema.change", NameZH: "修改数据库结构", NameEN: "Change database structure",
			DescriptionZH: "允许创建、修改或删除数据表结构。",
			DescriptionEN: "Allows creating, altering, or dropping table structures.",
			Category:      "write", ServiceScope: "one exact data source", Operations: []string{"POST", "PUT", "DELETE"},
			Rules: []CatalogRule{{Component: "_schema", VerbMask: 2}, {Component: "_schema/*", VerbMask: 20}}, Grantable: true,
			Risk: "high",
		},
		{
			ID: "sql.execute", NameZH: "执行原始 SQL", NameEN: "Execute raw SQL",
			DescriptionZH: "原始 SQL 可读取或修改任意对象，沿用现有规则要求 _sql 的全部动词；数据源自身的 raw_sql_allowed 与只读限制仍生效。",
			DescriptionEN: "Raw SQL may read or modify any object. Existing enforcement requires every verb on _sql; raw_sql_allowed and read-only service settings still apply.",
			Category:      "query", ServiceScope: "one exact data source", Operations: []string{"GET", "POST", "PUT", "PATCH", "DELETE"},
			Rules: []CatalogRule{{Component: "_sql", VerbMask: 31}}, Grantable: true, MCPTools: []string{"faucet_raw_sql"}, Risk: "high",
		},
		{
			ID: "procedure.list", NameZH: "查看存储过程列表", NameEN: "List stored procedures",
			DescriptionZH: "允许查看存储过程名称。",
			DescriptionEN: "Allows listing stored-procedure names.",
			Category:      "structure", ServiceScope: "one exact data source", Operations: []string{"GET"},
			Rules: []CatalogRule{{Component: "_proc", VerbMask: 1}}, Grantable: true, MCPTools: []string{},
		},
		{
			ID: "procedure.execute", NameZH: "执行存储过程", NameEN: "Execute stored procedures",
			DescriptionZH: "允许调用所选数据源的存储过程。",
			DescriptionEN: "Allows calling stored procedures in the selected data source.",
			Category:      "query", ServiceScope: "one exact data source", Operations: []string{"POST"},
			Rules: []CatalogRule{{Component: "_proc/*", VerbMask: 2}}, Grantable: true, MCPTools: []string{},
		},
		{
			ID: "admin.config", NameZH: "管理配置", NameEN: "Manage configuration",
			DescriptionZH: "角色和数据源管理接口仅接受管理员会话，不属于普通角色可授予的 RBAC 路径。",
			DescriptionEN: "Role and data-source management endpoints require an administrator session and are not grantable to ordinary roles.",
			Category:      "admin", ServiceScope: "administrator session", Operations: []string{},
			Rules: []CatalogRule{}, Grantable: false, MCPTools: []string{},
		},
	}
	for i := range items {
		if items[i].Operations == nil {
			items[i].Operations = []string{}
		}
		if items[i].Rules == nil {
			items[i].Rules = []CatalogRule{}
		}
		if items[i].MCPTools == nil {
			items[i].MCPTools = []string{}
		}
	}
	return items
}
