package rbac

import (
	"encoding/json"
	"testing"
)

func TestPermissionCatalogMCPToolsAreAlwaysArrays(t *testing.T) {
	encoded, err := json.Marshal(PermissionCatalog())
	if err != nil {
		t.Fatal(err)
	}
	var catalog []map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &catalog); err != nil {
		t.Fatal(err)
	}
	for _, permission := range catalog {
		var tools []string
		if err := json.Unmarshal(permission["mcp_tools"], &tools); err != nil {
			t.Errorf("mcp_tools must be a JSON array: %s: %v", permission["id"], err)
		}
		if tools == nil {
			t.Errorf("mcp_tools must not serialize as null: %s", permission["id"])
		}
	}
}

func TestPermissionCatalogBusinessMetadataIsComplete(t *testing.T) {
	knownCategories := map[string]bool{
		"datasource": true, "structure": true, "query": true, "knowledge_read": true,
		"knowledge_write": true, "knowledge_manage": true, "knowledge_publish": true,
		"write": true, "admin": true,
	}
	seen := make(map[string]bool)
	for _, permission := range PermissionCatalog() {
		if permission.ID == "" || permission.NameZH == "" || permission.NameEN == "" || permission.DescriptionZH == "" || permission.DescriptionEN == "" {
			t.Errorf("permission catalog entry is missing a business name or description: %+v", permission)
		}
		if !knownCategories[permission.Category] {
			t.Errorf("permission %q has an untranslated or unknown category %q", permission.ID, permission.Category)
		}
		seen[permission.Category] = true
		if permission.Rules == nil {
			t.Errorf("permission %q has no initialized rule mapping", permission.ID)
		}
	}
	for category := range knownCategories {
		if !seen[category] {
			t.Errorf("expected at least one registered permission in category %q", category)
		}
	}
}
