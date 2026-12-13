package handler

import (
	"context"
	"net/http"
	"testing"

	"github.com/faucetdb/faucet/internal/model"
)

func TestRESTTableHandlerUsesNormalizedDefaultSchemaName(t *testing.T) {
	env := newBatchTestEnv(t)
	if err := env.store.CreateService(context.Background(), &model.ServiceConfig{
		Name: "testdb", Driver: "mssql", Schema: "dbo", IsActive: true,
	}); err != nil {
		t.Fatal(err)
	}

	resp := env.do(t, http.MethodGet, "/api/v1/testdb/_table/dbo.users?limit=1", nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("schema-qualified query = %d: %s", resp.Code, resp.Body.String())
	}
	if resp := env.do(t, http.MethodGet, "/api/v1/testdb/_table/private.users?limit=1", nil); resp.Code != http.StatusBadRequest {
		t.Fatalf("non-default schema query = %d, want 400: %s", resp.Code, resp.Body.String())
	}
}
