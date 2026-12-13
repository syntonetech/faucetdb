package handler

import (
	"context"
	"strings"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/query"
	"github.com/faucetdb/faucet/internal/rbac"
)

func normalizeTableName(ctx context.Context, store *config.Store, serviceName, name string) (string, error) {
	if len(name) <= 63 && !strings.Contains(name, ".") {
		return query.NormalizeSchemaTableName(name, "", "")
	}
	svc, err := store.GetServiceByName(ctx, serviceName)
	if err != nil {
		return "", err
	}
	return query.NormalizeSchemaTableName(name, svc.Driver, svc.Schema)
}

// A collection grant alone must not expose the metadata of every object.
// Match the MCP catalog using a single role snapshot per listing.
func catalogAccess(ctx context.Context, store *config.Store, service, prefix string) (func(string) bool, error) {
	p := rbac.PrincipalFromContext(ctx)
	if p != nil && p.IsAdmin {
		return func(string) bool { return true }, nil
	}
	role, err := rbac.NewEnforcer(store).Role(ctx, p)
	if err != nil {
		return nil, err
	}
	return func(name string) bool {
		return query.ValidateIdentifier(name) == nil && rbac.Allowed(role.Access, service, prefix+name, model.VerbGet)
	}, nil
}
