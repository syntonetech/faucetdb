package handler

import (
	"context"
	"strings"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/query"
)

func normalizeTableName(ctx context.Context, store *config.Store, serviceName, name string) (string, error) {
	if !strings.Contains(name, ".") {
		return query.NormalizeSchemaTableName(name, "", "")
	}
	svc, err := store.GetServiceByName(ctx, serviceName)
	if err != nil {
		return "", err
	}
	return query.NormalizeSchemaTableName(name, svc.Driver, svc.Schema)
}
