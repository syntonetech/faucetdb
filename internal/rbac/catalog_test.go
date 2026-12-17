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
