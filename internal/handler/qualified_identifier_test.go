package handler

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"
	"testing"

	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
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

func TestQualifiedContractUsesShortKey(t *testing.T) {
	env := newBatchTestEnv(t)
	if err := env.store.CreateService(context.Background(), &model.ServiceConfig{Name: "testdb", Driver: "postgres", Schema: "public", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	h := NewContractHandler(env.registry, env.store)
	r := chi.NewRouter()
	r.Post("/{serviceName}/{tableName}", h.LockTable)
	r.Get("/{serviceName}/{tableName}", h.GetContract)
	r.Delete("/{serviceName}/{tableName}", h.UnlockTable)
	env.router = r
	for _, tc := range []struct {
		method, name string
		status       int
	}{{"POST", "public.users", 201}, {"GET", "users", 200}, {"GET", "other.users", 400}, {"DELETE", "public.users", 200}, {"GET", "users", 404}} {
		if got := env.do(t, tc.method, "/testdb/"+tc.name, nil); got.Code != tc.status {
			t.Fatalf("%s %s: %d", tc.method, tc.name, got.Code)
		}
	}
}

func TestCatalogObjectGrants(t *testing.T) {
	env := newBatchTestEnv(t)
	ctx := context.Background()
	role := &model.Role{Name: "scoped", IsActive: true}
	if err := env.store.CreateRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := env.store.SetRoleAccess(ctx, role.ID, []model.RoleAccess{{ServiceName: "testdb", Component: "_schema", VerbMask: model.VerbGet}, {ServiceName: "testdb", Component: "_schema/users", VerbMask: model.VerbGet}}); err != nil {
		t.Fatal(err)
	}
	ctx = rbac.WithPrincipal(ctx, &rbac.Principal{Type: rbac.PrincipalAPIKey, RoleID: role.ID})
	allowed, err := catalogAccess(ctx, env.store, "testdb", "_schema/")
	if err != nil || !allowed("users") || allowed("orders") || allowed("users/other") {
		t.Fatal("unexpected catalog grants", err)
	}
}
