package knowledge

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateApprovedExample(t *testing.T) {
	data, err := schemaFS.ReadFile("Faucet-Business-Knowledge-1.0.0.example.json")
	if err != nil {
		t.Fatal(err)
	}
	file, issues := ValidateExchange(data)
	if len(issues) != 0 {
		t.Fatalf("example invalid: %+v", issues)
	}
	if len(file.Items) != 10 {
		t.Fatalf("items = %d, want 10", len(file.Items))
	}
}

func TestValidateExchangeTrustBoundary(t *testing.T) {
	base, err := schemaFS.ReadFile("Faucet-Business-Knowledge-1.0.0.example.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Run("unknown version is rejected", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		file["schema_version"] = "1.0.1"
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("unknown exact schema version was accepted")
		}
	})
	t.Run("external review fields are rejected", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		items := file["items"].([]any)
		items[0].(map[string]any)["validation"] = map[string]any{"status": "verified", "validated_by": "attacker"}
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("external review assertion was accepted")
		}
	})
	t.Run("credential-like content is rejected", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		items := file["items"].([]any)
		items[0].(map[string]any)["description"] = "password=hunter2"
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("credential-like content was accepted")
		}
	})
	t.Run("ODBC Pwd alias is rejected", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		items := file["items"].([]any)
		items[0].(map[string]any)["description"] = "Server=db;Database=erp;User Id=svc;Pwd=example-only;"
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("ODBC Pwd credential alias was accepted")
		}
	})
	t.Run("duplicate object properties are rejected", func(t *testing.T) {
		data := bytes.Replace(base, []byte(`"format": "faucet.business-knowledge"`), []byte(`"format": "faucet.business-knowledge", "format": "faucet.business-knowledge"`), 1)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("duplicate JSON property was accepted")
		}
	})
	t.Run("SQL item requires explicit targets", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		items := file["items"].([]any)
		for _, raw := range items {
			item := raw.(map[string]any)
			payload := item["payload"].(map[string]any)
			if payload["artifact_type"] == "query_template" {
				item["targets"] = []any{}
				break
			}
		}
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("targetless query template was accepted")
		}
	})
	t.Run("duplicate natural key and locale are rejected across kinds", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		items := file["items"].([]any)
		first := items[0].(map[string]any)
		second := items[1].(map[string]any)
		second["key"] = first["key"]
		second["locale"] = first["locale"]
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("natural key duplicate with another kind was accepted")
		}
	})
	t.Run("per-item UTF-8 JSON byte limit is enforced", func(t *testing.T) {
		var file map[string]any
		if err := json.Unmarshal(base, &file); err != nil {
			t.Fatal(err)
		}
		item := file["items"].([]any)[0].(map[string]any)
		item["description"] = strings.Repeat("x", MaxKnowledgeBytes+1)
		data, _ := json.Marshal(file)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("knowledge item over 32 KiB was accepted")
		}
	})
	t.Run("32 MiB file size is enforced before JSON parsing", func(t *testing.T) {
		data := make([]byte, MaxImportBytes+1)
		if _, issues := ValidateExchange(data); len(issues) == 0 {
			t.Fatal("import over 32 MiB was accepted")
		}
	})
}
