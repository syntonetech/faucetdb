package config

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
)

func TestApplyKnowledgeImportRollsBackPartialWrites(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	adminID, serviceID := seedKnowledgeImportStore(t, s, ctx)
	first := datasourceKnowledgeItem("datasource.atomic-import")
	second := first
	second.Title = "duplicate key should fail after first insert"
	plan := knowledge.ImportPlan{Items: []knowledge.PlanItem{
		{Item: first, Action: "create"},
		{Item: second, Action: "create"},
	}}
	const token = "atomic-import-rollback-test"
	if err := s.PutKnowledgePlan(ctx, token, serviceID, adminID, "import", "fixture-sha256", plan, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyKnowledgeImport(ctx, token, serviceID, adminID, plan, true, "approved import"); err == nil {
		t.Fatal("duplicate natural key did not fail the second insert")
	}
	var itemCount, auditCount int
	if err := s.db.Get(&itemCount, `SELECT COUNT(*) FROM business_knowledge WHERE service_id=?`, serviceID); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Get(&auditCount, `SELECT COUNT(*) FROM business_knowledge_audit WHERE service_id=?`, serviceID); err != nil {
		t.Fatal(err)
	}
	if itemCount != 0 || auditCount != 0 {
		t.Fatalf("failed import left partial state: items=%d audit=%d", itemCount, auditCount)
	}
	var persisted knowledge.ImportPlan
	if _, err := s.GetKnowledgePlan(ctx, token, serviceID, adminID, "import", &persisted); err != nil {
		t.Fatalf("failed import consumed the preview plan: %v", err)
	}
	if len(persisted.Items) != 2 {
		t.Fatalf("persisted plan items=%d, want 2", len(persisted.Items))
	}
}

func TestConcurrentKnowledgeReviewsUseRevisionCompareAndSwap(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	adminID, serviceID := seedKnowledgeImportStore(t, s, ctx)
	item := datasourceKnowledgeItem("datasource.concurrent-review")
	record, err := s.CreateKnowledge(ctx, serviceID, item, map[int]string{}, adminID, false, "", "current")
	if err != nil {
		t.Fatal(err)
	}
	plan := knowledge.ReviewPlan{Action: "approve", IDs: []int64{record.ID}, Revisions: map[string]int64{"1": record.Revision}}
	tokens := []string{"concurrent-review-a", "concurrent-review-b"}
	for _, token := range tokens {
		if err := s.PutKnowledgePlan(ctx, token, serviceID, adminID, "review", "", plan, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	start := make(chan struct{})
	errs := make(chan error, len(tokens))
	var wg sync.WaitGroup
	for _, token := range tokens {
		wg.Add(1)
		go func(token string) {
			defer wg.Done()
			<-start
			errs <- s.ApplyKnowledgeReview(ctx, token, serviceID, adminID, plan)
		}(token)
	}
	close(start)
	wg.Wait()
	close(errs)
	succeeded, conflicted := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrKnowledgeConflict):
			conflicted++
		default:
			t.Fatalf("unexpected concurrent review result: %v", err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent outcomes: succeeded=%d conflicted=%d, want 1 each", succeeded, conflicted)
	}
	updated, err := s.GetKnowledge(ctx, serviceID, record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != record.Revision+1 || updated.ReviewStatus != "verified" || updated.ReviewerAdminID == nil || *updated.ReviewerAdminID != adminID {
		t.Fatalf("unexpected final review state: revision=%d status=%s reviewer=%v", updated.Revision, updated.ReviewStatus, updated.ReviewerAdminID)
	}
	var approvals int
	if err := s.db.Get(&approvals, `SELECT COUNT(*) FROM business_knowledge_audit WHERE service_id=? AND operation='approve'`, serviceID); err != nil {
		t.Fatal(err)
	}
	if approvals != 1 {
		t.Fatalf("approval audit count=%d, want 1", approvals)
	}
}

func seedKnowledgeImportStore(t *testing.T, s *Store, ctx context.Context) (adminID, serviceID int64) {
	t.Helper()
	if _, err := s.db.Exec(`INSERT INTO admins(email,password_hash,name) VALUES('knowledge-import@example.invalid','hash','Knowledge Import Test')`); err != nil {
		t.Fatal(err)
	}
	if err := s.db.Get(&adminID, `SELECT id FROM admins WHERE email='knowledge-import@example.invalid'`); err != nil {
		t.Fatal(err)
	}
	service := &model.ServiceConfig{Name: "knowledge-import-db", Driver: "sqlite", DSN: "file:knowledge-import.db", Schema: "main", IsActive: true, Pool: model.DefaultPoolConfig(), Timeouts: model.DefaultTimeoutConfig("sqlite")}
	if err := s.CreateService(ctx, service); err != nil {
		t.Fatal(err)
	}
	return adminID, service.ID
}

func datasourceKnowledgeItem(key string) knowledge.ExchangeItem {
	return knowledge.ExchangeItem{
		Key: key, Kind: "A", Locale: "zh-CN", Title: "测试数据源", Description: "业务说明", Targets: []knowledge.Target{},
		Sensitivity: "internal", Source: knowledge.Source{Type: "manual"}, PayloadSchemaVersion: knowledge.SchemaVersion,
		Payload: map[string]any{"system_name": "Knowledge", "chinese_name": "知识库", "purpose": "用途", "scope": "范围", "naming_rules": []any{}, "query_cautions": []any{}},
	}
}
