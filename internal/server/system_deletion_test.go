package server

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/model"
)

func TestPermanentDeletionRoutesRequireAdminSession(t *testing.T) {
	env := newTestEnv(t)
	env.seedAdmin(t)
	token := env.adminToken(t)

	keyRole := &model.Role{Name: "target-key-role", IsActive: true}
	if err := env.store.CreateRole(context.Background(), keyRole); err != nil {
		t.Fatalf("create target key role: %v", err)
	}
	callerRole := &model.Role{Name: "caller-role", IsActive: true}
	if err := env.store.CreateRole(context.Background(), callerRole); err != nil {
		t.Fatalf("create caller role: %v", err)
	}
	roleToDelete := &model.Role{Name: "target-role", IsActive: false}
	if err := env.store.CreateRole(context.Background(), roleToDelete); err != nil {
		t.Fatalf("create target role: %v", err)
	}

	const targetRaw = "faucet_revoked_target_for_server_test"
	target := &model.APIKey{
		KeyHash: config.HashAPIKey(targetRaw), KeyPrefix: "faucet_t", Label: "Revoked target",
		RoleID: keyRole.ID, IsActive: false,
	}
	if err := env.store.CreateAPIKey(context.Background(), target); err != nil {
		t.Fatalf("create revoked target key: %v", err)
	}
	const callerRaw = "faucet_active_caller_for_server_test"
	caller := &model.APIKey{
		KeyHash: config.HashAPIKey(callerRaw), KeyPrefix: "faucet_c", Label: "Active caller",
		RoleID: callerRole.ID, IsActive: true,
	}
	if err := env.store.CreateAPIKey(context.Background(), caller); err != nil {
		t.Fatalf("create caller key: %v", err)
	}

	rr := env.doAPIKey(t, http.MethodDelete, fmt.Sprintf("/api/v1/system/api-key/%d/permanent", target.ID), nil, callerRaw)
	assertStatus(t, rr, http.StatusForbidden)
	rr = env.doAPIKey(t, http.MethodDelete, fmt.Sprintf("/api/v1/system/role/%d", roleToDelete.ID), nil, callerRaw)
	assertStatus(t, rr, http.StatusForbidden)

	rr = env.doAuth(t, http.MethodDelete, fmt.Sprintf("/api/v1/system/role/%d", roleToDelete.ID), nil, token)
	assertStatus(t, rr, http.StatusOK)
	rr = env.doAuth(t, http.MethodDelete, fmt.Sprintf("/api/v1/system/api-key/%d/permanent", target.ID), nil, token)
	assertStatus(t, rr, http.StatusOK)
	if _, err := env.authSvc.ValidateAPIKey(context.Background(), targetRaw); err == nil {
		t.Fatal("permanently deleted key still authenticates")
	}
	if _, err := env.authSvc.ValidateAPIKey(context.Background(), callerRaw); err != nil {
		t.Fatalf("permanent deletion affected unrelated key: %v", err)
	}
}
