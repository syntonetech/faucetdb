package mcp

import (
	"strings"
	"testing"
	"unicode"
)

const bilingualDescriptionMarker = "\n\n中文说明："

func TestRegisteredToolDescriptionsRetainEnglishAndAddChinese(t *testing.T) {
	expectedArguments := map[string][]string{
		"faucet_search_knowledge":          {"service", "query", "kind", "locale", "object", "column", "include_unpublished", "limit", "offset"},
		"faucet_get_knowledge":             {"service", "id", "include_unpublished", "include_artifact"},
		"faucet_list_services":             {"include_business_context"},
		"faucet_list_tables":               {"service", "schema", "search", "object_type", "limit", "offset", "include_columns", "include_business_context"},
		"faucet_search_schema":             {"service", "search", "schema", "object_type", "limit", "offset", "include_business_context"},
		"faucet_describe_tables":           {"service", "tables", "include", "include_business_context"},
		"faucet_describe_table":            {"service", "table", "include", "include_business_context"},
		"faucet_query":                     {"service", "table", "filter", "fields", "group", "order", "limit", "offset"},
		"faucet_insert":                    {"service", "table", "records"},
		"faucet_update":                    {"service", "table", "filter", "record"},
		"faucet_delete":                    {"service", "table", "filter"},
		"faucet_raw_sql":                   {"service", "sql", "params", "timeout", "limit"},
		"faucet_create_knowledge":          {"service", "item", "approve", "review_note"},
		"faucet_update_knowledge":          {"service", "id", "revision", "item", "approve", "review_note"},
		"faucet_validate_knowledge_import": {"service", "file"},
		"faucet_apply_knowledge_import":    {"service", "plan_token", "file_sha256", "approve", "review_note"},
		"faucet_export_knowledge":          {"service", "limit", "offset", "kind", "locale", "target", "include_retired"},
		"faucet_review_knowledge":          {"service", "ids", "kind", "state", "review_status", "target_object", "q"},
		"faucet_revoke_knowledge":          {"service", "ids", "kind", "state", "review_status", "target_object", "q"},
		"faucet_delete_knowledge":          {"service", "id", "revision"},
		"faucet_list_knowledge_audit":      {"service", "limit", "before_id", "operation", "natural_key"},
	}
	englishStarts := map[string]string{
		"faucet_search_knowledge":          "Search approved business knowledge for one database service.",
		"faucet_get_knowledge":             "Read one approved business knowledge item returned by faucet_search_knowledge.",
		"faucet_list_services":             "List all database services configured in Faucet.",
		"faucet_list_tables":               "List a bounded page of database objects",
		"faucet_search_schema":             "Search table/view names, column names, and comments",
		"faucet_describe_tables":           "Describe up to 20 explicitly named tables/views",
		"faucet_describe_table":            "Get the detailed schema for a specific table",
		"faucet_query":                     "Query records from a database table with optional filtering",
		"faucet_insert":                    "Insert one or more records into a database table.",
		"faucet_update":                    "Update records in a database table that match a filter expression.",
		"faucet_delete":                    "Delete records from a database table that match a filter expression.",
		"faucet_raw_sql":                   "Execute a raw SQL query against a database service.",
		"faucet_create_knowledge":          "Create one draft business-knowledge item.",
		"faucet_update_knowledge":          "Update one existing item by stable ID and expected revision.",
		"faucet_validate_knowledge_import": "Validate an exchange file and create a short-lived, actor-bound import plan.",
		"faucet_apply_knowledge_import":    "Apply one validated import plan atomically.",
		"faucet_export_knowledge":          "Export an authorized page in the existing Faucet knowledge exchange format.",
		"faucet_review_knowledge":          "Preview and atomically publish selected knowledge items.",
		"faucet_revoke_knowledge":          "Preview and atomically revoke publication for selected items.",
		"faucet_delete_knowledge":          "Retire one knowledge item using its stable ID and expected revision.",
		"faucet_list_knowledge_audit":      "List authorized knowledge-maintenance audit entries using a backward cursor.",
	}

	tools := NewMCPServer(nil, nil, nil).Server().ListTools()
	if len(tools) != len(expectedArguments) {
		t.Fatalf("registered tool count = %d, want %d", len(tools), len(expectedArguments))
	}

	for name, argumentNames := range expectedArguments {
		registered, ok := tools[name]
		if !ok {
			t.Fatalf("tool %q is not registered", name)
		}
		if registered.Tool.Name != name {
			t.Errorf("tool map key %q has name %q", name, registered.Tool.Name)
		}
		english, _, ok := splitBilingualMCPDescription(registered.Tool.Description)
		if !ok {
			t.Errorf("tool %q description is not bilingual", name)
		} else if !strings.HasPrefix(english, englishStarts[name]) {
			t.Errorf("tool %q English description no longer starts with %q", name, englishStarts[name])
		}

		properties := registered.Tool.InputSchema.Properties
		if len(properties) != len(argumentNames) {
			t.Errorf("tool %q argument count = %d, want %d", name, len(properties), len(argumentNames))
		}
		for _, argumentName := range argumentNames {
			property, exists := properties[argumentName]
			if !exists {
				t.Errorf("tool %q is missing argument %q", name, argumentName)
				continue
			}
			propertySchema, ok := property.(map[string]any)
			if !ok {
				t.Errorf("tool %q argument %q schema has type %T", name, argumentName, property)
				continue
			}
			description, ok := propertySchema["description"].(string)
			if !ok {
				t.Errorf("tool %q argument %q has no string description", name, argumentName)
				continue
			}
			if _, _, ok := splitBilingualMCPDescription(description); !ok {
				t.Errorf("tool %q argument %q description is not bilingual", name, argumentName)
			}
		}
	}
}

func splitBilingualMCPDescription(description string) (english, chinese string, ok bool) {
	if strings.Count(description, bilingualDescriptionMarker) != 1 {
		return "", "", false
	}
	english, chinese, _ = strings.Cut(description, bilingualDescriptionMarker)
	chinese = strings.TrimSpace(chinese)
	if strings.TrimSpace(english) == "" || chinese == "" {
		return english, chinese, false
	}
	for _, r := range chinese {
		if unicode.Is(unicode.Han, r) {
			return english, chinese, true
		}
	}
	return english, chinese, false
}
