package config

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
)

func TestKnowledgeV9MigrationIsIdempotentAndAtomic(t *testing.T) {
	s := newTestStore(t)
	if err := s.migrateKnowledgeV9(); err != nil {
		t.Fatalf("second v9 migration: %v", err)
	}
	for _, table := range []string{"business_knowledge_plans", "business_knowledge_audit", "business_knowledge_targets", "business_knowledge"} {
		if _, err := s.db.Exec(`DROP TABLE ` + table); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(`CREATE TABLE business_knowledge_targets (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := s.migrateKnowledgeV9(); err == nil {
		t.Fatal("expected malformed preexisting v9 table to abort migration")
	}
	for _, table := range []string{"business_knowledge", "business_knowledge_audit", "business_knowledge_plans"} {
		var count int
		if err := s.db.Get(&count, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("table %s escaped rolled-back migration", table)
		}
	}
}

func TestKnowledgeRevisionReviewAndImportTransaction(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO admins(email,password_hash,name) VALUES('knowledge-test@example.invalid','hash','Knowledge Test')`); err != nil {
		t.Fatal(err)
	}
	var adminID int64
	if err := s.db.Get(&adminID, `SELECT id FROM admins WHERE email='knowledge-test@example.invalid'`); err != nil {
		t.Fatal(err)
	}
	svc := &model.ServiceConfig{Name: "knowledge-db", Driver: "sqlite", DSN: "file:test.db", Schema: "main", IsActive: true, Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("sqlite")}
	if err := s.CreateService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	item := knowledge.ExchangeItem{Key: "datasource.knowledge-db", Kind: "A", Locale: "zh-CN", Title: "测试数据源", Description: "业务说明", Targets: []knowledge.Target{}, Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: knowledge.SchemaVersion, Payload: map[string]any{"system_name": "Knowledge", "chinese_name": "知识库", "purpose": "用途", "scope": "范围", "naming_rules": []any{}, "query_cautions": []any{}}}
	record, err := s.CreateKnowledge(ctx, svc.ID, item, map[int]string{}, adminID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	if record.ReviewStatus != "needs_review" || record.ReviewerAdminID != nil {
		t.Fatalf("unexpected importer review state: %+v", record)
	}
	updated := item
	updated.Title = "更新后的数据源"
	record, err = s.UpdateKnowledge(ctx, svc.ID, record.ID, record.Revision, updated, map[int]string{}, adminID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	if record.ReviewStatus != "needs_review" || record.Revision != 2 {
		t.Fatalf("update should require review, got state=%s revision=%d", record.ReviewStatus, record.Revision)
	}
	if listed, total, err := s.ListKnowledge(ctx, svc.ID, knowledge.ListFilter{Query: "更新", Limit: 10}); err != nil || total != 1 || len(listed) != 1 {
		t.Fatalf("search filter: total=%d len=%d err=%v", total, len(listed), err)
	}
	tableKnowledge := knowledge.ExchangeItem{Key: "table.users", Kind: "B", Locale: "zh-CN", Title: "用户表", Targets: []knowledge.Target{{SchemaName: "main", ObjectType: "table", ObjectName: "users", Role: "primary"}}, Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: knowledge.SchemaVersion, Payload: map[string]any{"object_type": "table", "chinese_name": "用户", "purpose": "账户", "grain": "每行一个用户", "category": "master", "common_filters": []any{}, "recommendation": "normal"}}
	if _, err := s.CreateKnowledge(ctx, svc.ID, tableKnowledge, map[int]string{}, adminID, true, "approved", "current"); err != nil {
		t.Fatal(err)
	}
	byTarget, err := s.ListKnowledgeForTarget(ctx, svc.ID, "users", 100)
	if err != nil || len(byTarget) != 1 || byTarget[0].Key != "table.users" {
		t.Fatalf("target lookup = %+v, err=%v; want only table.users", byTarget, err)
	}
	if _, err = s.UpdateKnowledge(ctx, svc.ID, record.ID, 1, item, map[int]string{}, adminID, false, "", "current"); !errors.Is(err, ErrKnowledgeConflict) {
		t.Fatalf("stale revision error=%v", err)
	}
	plan := knowledge.ReviewPlan{Action: "approve", IDs: []int64{record.ID}, Revisions: map[string]int64{"1": record.Revision}}
	token := "review-test-token"
	if err := s.PutKnowledgePlan(ctx, token, svc.ID, adminID, "review", "", plan, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyKnowledgeReview(ctx, token, svc.ID, adminID, plan); err != nil {
		t.Fatal(err)
	}
	approved, err := s.GetKnowledge(ctx, svc.ID, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if approved.ReviewStatus != "verified" || approved.ReviewerAdminID == nil || *approved.ReviewerAdminID != adminID || approved.ReviewedAt == nil {
		t.Fatalf("review metadata not server generated: %+v", approved)
	}
	if err := s.ApplyKnowledgeReview(ctx, token, svc.ID, adminID, plan); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reused review plan error=%v", err)
	}
	plan = knowledge.ReviewPlan{Action: "revoke", IDs: []int64{record.ID}, Revisions: map[string]int64{"1": approved.Revision}}
	token = "review-revoke-test-token"
	if err := s.PutKnowledgePlan(ctx, token, svc.ID, adminID, "review", "", plan, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyKnowledgeReview(ctx, token, svc.ID, adminID, plan); err != nil {
		t.Fatal(err)
	}
	revoked, err := s.GetKnowledge(ctx, svc.ID, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revoked.ReviewStatus != "revoked" || revoked.ReviewerAdminID == nil || *revoked.ReviewerAdminID != adminID || revoked.ReviewedAt == nil {
		t.Fatalf("revocation metadata not server generated: %+v", revoked)
	}
}
