package handler

import (
	"testing"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
)

func TestPhysicalKnowledgeRelationshipMatchesForeignKeyColumns(t *testing.T) {
	schema := &model.Schema{Tables: []model.TableSchema{
		{
			Schema: "main", Name: "orders", Type: "table",
			Columns: []model.Column{{Name: "customer_id"}, {Name: "tenant_id"}, {Name: "other_id"}},
			ForeignKeys: []model.ForeignKey{
				{Name: "fk_orders_customers", Position: 1, ColumnName: "customer_id", ReferencedTable: "customers", ReferencedColumn: "id"},
				{Name: "fk_orders_customers", Position: 2, ColumnName: "tenant_id", ReferencedTable: "customers", ReferencedColumn: "tenant_id"},
			},
		},
		{Schema: "main", Name: "customers", Type: "table", Columns: []model.Column{{Name: "id"}, {Name: "tenant_id"}}},
	}}
	item := knowledge.ExchangeItem{
		Kind: "D",
		Targets: []knowledge.Target{
			{SchemaName: "main", ObjectType: "table", ObjectName: "orders", Role: "source"},
			{SchemaName: "main", ObjectType: "table", ObjectName: "customers", Role: "target"},
		},
		Payload: map[string]any{
			"origin": "physical", "physical_fk_name": "fk_orders_customers",
			"join_keys": []any{
				map[string]any{"source_column": "other_id", "target_column": "id"},
				map[string]any{"source_column": "tenant_id", "target_column": "tenant_id"},
			},
		},
	}
	if _, _, err := validateTargetsAgainstSchema(item, schema); err == nil {
		t.Fatal("physical relationship using non-FK source column was accepted")
	}
	item.Payload["join_keys"] = []any{map[string]any{"source_column": "customer_id", "target_column": "id"}}
	if _, _, err := validateTargetsAgainstSchema(item, schema); err == nil {
		t.Fatal("partial composite physical relationship was accepted")
	}
	item.Payload["join_keys"] = []any{
		map[string]any{"source_column": "customer_id", "target_column": "id"},
		map[string]any{"source_column": "tenant_id", "target_column": "tenant_id"},
	}
	if _, _, err := validateTargetsAgainstSchema(item, schema); err != nil {
		t.Fatalf("physical relationship matching FK columns was rejected: %v", err)
	}
}
