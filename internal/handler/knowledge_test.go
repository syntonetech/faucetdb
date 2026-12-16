package handler

import (
	"testing"

	"github.com/faucetdb/faucet/internal/knowledge"
)

func TestChangedKnowledgeFieldsIgnoresStoredTargetFingerprint(t *testing.T) {
	old := knowledge.ExchangeItem{
		Key: "table.users", Kind: "B", Locale: "zh-CN", Title: "用户表", Targets: []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "users", Role: "primary", Fingerprint: "db-fingerprint"}},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: "1.0.0", Payload: map[string]any{"object_type": "table"},
	}
	next := old
	next.Targets = []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "users", Role: "primary"}}
	if changed := changedKnowledgeFields(old, next); len(changed) != 0 {
		t.Fatalf("unchanged import reported stored-only differences: %v", changed)
	}
	next.Sensitivity = "restricted"
	if changed := changedKnowledgeFields(old, next); len(changed) != 1 || changed[0] != "sensitivity" {
		t.Fatalf("sensitivity change fields = %v, want [sensitivity]", changed)
	}
}
