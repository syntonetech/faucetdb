package rbac

// Permission Catalog is a business-facing description of RBAC rules and
// Faucet-level capabilities. Database permissions use the existing component
// and verb matcher; knowledge permissions use an explicit permission_id field
// so historical wildcard rules cannot grant new knowledge operations.

type CatalogRule struct {
	Component    string `json:"component"`
	VerbMask     int    `json:"verb_mask"`
	PermissionID string `json:"permission_id,omitempty"`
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
	ObjectScoped  bool          `json:"object_scoped"`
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
			Category:      "knowledge_read", ServiceScope: "one exact data source", Operations: []string{"GET"},
			Rules: []CatalogRule{{Component: "_knowledge", VerbMask: 1}, {Component: "_knowledge/*", VerbMask: 1}, {Component: "_schema/*", VerbMask: 1}}, Grantable: true,
			MCPTools: []string{"faucet_search_knowledge", "faucet_get_knowledge"},
		},
		knowledgeCapability("knowledge.read_unpublished", "查看未发布知识", "Read unpublished knowledge", "允许查看当前数据源和对象范围内未审核或已撤销的知识。受限知识和管理员专属知识仍只对管理员开放。", "Allows reading unreviewed or revoked knowledge within the selected data source and object scope. Restricted and administrator-only knowledge remains administrator-only.", "knowledge_read"),
		knowledgeCapability("knowledge.create", "新增知识", "Create knowledge", "允许在获准的数据源及对象范围内新增待审核知识。该权限不包含发布。", "Allows creating knowledge in the granted data-source and object scope. New items remain pending review; this does not grant publishing.", "knowledge_write"),
		knowledgeCapability("knowledge.update", "修订知识", "Update knowledge", "允许修订获准范围内的知识；修改后按现有生命周期重新进入审核。", "Allows revising knowledge within the granted scope. Edits follow the existing review lifecycle.", "knowledge_write"),
		knowledgeCapability("knowledge.import", "批量导入知识", "Import knowledge", "允许预检并原子执行授权范围内的知识导入和增量更新；不包含发布。", "Allows previewing and atomically applying imports and incremental updates within the granted scope; publishing is separate.", "knowledge_write"),
		{
			ID: KnowledgeKeyNamespacePermissionID, NameZH: "查看全服务自然键冲突元数据", NameEN: "View service-wide natural-key conflict metadata",
			DescriptionZH: "必须与新增、修订或导入权限同时授予，才能访问全服务自然键命名空间并分辨键冲突。不会授予知识内容读取或对象修改权限。",
			DescriptionEN: "Must be granted alongside create, update, or import to inspect the service-wide natural-key namespace and distinguish key conflicts. It does not grant knowledge-content reads or object-scope write access.",
			Category:      "knowledge_write", ServiceScope: "one exact data source; entire natural-key namespace", Operations: []string{"knowledge namespace metadata"},
			Rules: []CatalogRule{{Component: "_knowledge/*", VerbMask: 0, PermissionID: KnowledgeKeyNamespacePermissionID}}, Grantable: true,
			ObjectScoped: false, MCPTools: []string{},
		},
		knowledgeCapability("knowledge.export", "导出知识", "Export knowledge", "允许分页导出授权范围内可读取的知识。", "Allows paginated export of knowledge readable within the granted scope.", "knowledge_manage"),
		knowledgeCapability("knowledge.publish", "审核发布知识", "Review and publish knowledge", "允许审核并发布授权范围内的知识。审核人及时间由 Faucet 记录。", "Allows reviewing and publishing knowledge within the granted scope. Faucet records the reviewer and time.", "knowledge_publish"),
		knowledgeCapability("knowledge.revoke", "撤销知识发布", "Revoke knowledge publication", "允许撤销授权范围内知识的发布状态。", "Allows revoking publication of knowledge within the granted scope.", "knowledge_publish"),
		knowledgeCapability("knowledge.delete", "删除知识", "Delete knowledge", "允许将授权范围内的知识退役；删除操作保留历史记录。", "Allows retiring knowledge within the granted scope; history is retained.", "knowledge_manage"),
		knowledgeCapability("knowledge.audit", "查看知识维护审计", "View knowledge audit", "允许查看授权范围内的知识维护历史。审计内容不会包含凭据。", "Allows viewing knowledge-maintenance history within the granted scope. Audit data excludes credentials.", "knowledge_manage"),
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

func knowledgeCapability(id, nameZH, nameEN, descriptionZH, descriptionEN, category string) PermissionDefinition {
	return PermissionDefinition{
		ID: id, NameZH: nameZH, NameEN: nameEN,
		DescriptionZH: descriptionZH, DescriptionEN: descriptionEN,
		Category: category, ServiceScope: "one exact data source and selected knowledge-object scope",
		Operations: []string{"knowledge capability"},
		Rules:      []CatalogRule{{Component: "_knowledge/*", VerbMask: 0, PermissionID: id}},
		Grantable:  true, ObjectScoped: true, MCPTools: []string{},
	}
}
