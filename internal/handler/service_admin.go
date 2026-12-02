package handler

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

const databaseDiscoveryTimeout = 15 * time.Second

type renameRuleImpact struct {
	RoleID       int64  `json:"role_id"`
	RoleName     string `json:"role_name"`
	ServiceMatch string `json:"service_pattern"`
	Component    string `json:"component"`
	VerbMask     int    `json:"verb_mask"`
	OldMatches   bool   `json:"old_matches"`
	NewMatches   bool   `json:"new_matches"`
}

// DiscoverDatabases enumerates databases for an admin-supplied connection.
// The endpoint is registered only inside the administrator-authenticated
// management route group and never persists or registers the temporary DSN.
func (h *SystemHandler) DiscoverDatabases(w http.ResponseWriter, r *http.Request) {
	var request model.ServiceConfig
	present, err := readJSONFields(r, &request)
	if err != nil {
		writeError(w, 400, "Invalid request body: "+err.Error())
		return
	}
	if request.Driver != "mssql" && request.Driver != "postgres" {
		writeError(w, 400, "Database discovery is available for SQL Server and PostgreSQL only")
		return
	}
	if request.Connection == nil || request.DSN != "" {
		writeError(w, 400, "Use the structured connection fields to discover databases")
		return
	}

	existingDSN := ""
	if request.Name != "" {
		if existing, getErr := h.store.GetServiceByName(r.Context(), request.Name); getErr == nil && existing.Driver == request.Driver {
			existingDSN = existing.DSN
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), databaseDiscoveryTimeout)
	defer cancel()
	items, err := h.discoverDatabaseCandidates(ctx, request.Driver, existingDSN, *request.Connection)
	if err != nil {
		writeJSON(w, 422, map[string]interface{}{"error": safeDiscoveryError(request.Driver, err)})
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	writeJSON(w, 200, map[string]interface{}{"databases": items, "count": len(items)})
	_ = present // The password field may be omitted when editing an existing service.
}

func (h *SystemHandler) discoverDatabaseCandidates(ctx context.Context, driver, existingDSN string, input model.ConnectionParams) ([]connector.DatabaseInfo, error) {
	params := connector.MergeStoredPassword(driver, existingDSN, input)
	candidates := make([]string, 0, 3)
	if driver == "mssql" {
		candidates = append(candidates, "master")
	} else {
		candidates = append(candidates, "postgres")
	}
	if input.Database != "" && input.Database != candidates[0] {
		candidates = append(candidates, input.Database)
	}
	if driver == "postgres" && input.Database != "template1" {
		candidates = append(candidates, "template1")
	}
	var lastErr error
	for _, database := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate := params
		candidate.Database = database
		dsn, err := connector.BuildDSN(driver, candidate)
		if err != nil {
			return nil, fmt.Errorf("invalid connection fields: %w", err)
		}
		// Preserve DSN-only options such as root certificates and failover
		// settings while replacing only the initial database.
		dsn = connector.KeepExtraParams(driver, existingDSN, dsn)
		dsn, err = setDiscoveryConnectTimeout(driver, dsn)
		if err != nil {
			return nil, errors.New("invalid discovery DSN")
		}
		items, discoverErr := h.registry.DiscoverDatabases(ctx, connector.ConnectionConfig{Driver: driver, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
		if discoverErr == nil {
			return items, nil
		}
		lastErr = discoverErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, lastErr
}

func setDiscoveryConnectTimeout(driver, dsn string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" {
		return "", errors.New("invalid DSN")
	}
	q := u.Query()
	if driver == "postgres" {
		q.Set("connect_timeout", "5")
	} else if driver == "mssql" {
		for key := range q {
			if strings.EqualFold(key, "connection timeout") {
				q.Del(key)
			}
		}
		q.Set("connection timeout", "5")
	} else {
		return "", errors.New("unsupported discovery driver")
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func safeDiscoveryError(driver string, err error) string {
	message := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(message, "timeout"), strings.Contains(message, "timed out"):
		return "Connection timed out while discovering databases. Check the host, port, firewall, and database response."
	case strings.Contains(message, "password"), strings.Contains(message, "login failed"), strings.Contains(message, "authentication"), strings.Contains(message, "invalid authorization"):
		return "The database rejected the supplied credentials. Verify the username and password."
	case strings.Contains(message, "certificate"), strings.Contains(message, "tls"), strings.Contains(message, "ssl"), strings.Contains(message, "x509"):
		return "TLS negotiation failed. Verify the TLS mode and certificate settings."
	case strings.Contains(message, "permission"), strings.Contains(message, "denied"), strings.Contains(message, "not authorized"):
		return "Connected, but this account cannot enumerate databases. Enter a database name manually or ask the database administrator to grant catalog visibility."
	default:
		return fmt.Sprintf("Could not discover %s databases. Check the connection settings, then enter a database name manually.", map[string]string{"mssql": "SQL Server", "postgres": "PostgreSQL"}[driver])
	}
}

// PreviewServiceRename reports the exact-role rules that will move and any
// wildcard rule whose effective match changes between the old and new name.
func (h *SystemHandler) PreviewServiceRename(w http.ResponseWriter, r *http.Request) {
	oldName := chi.URLParam(r, "serviceName")
	var request struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, 400, "Invalid request body: "+err.Error())
		return
	}
	if err := validateServiceAPIName(request.Name); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	svc, err := h.store.GetServiceByName(r.Context(), oldName)
	if err != nil {
		writeError(w, 404, "Service not found")
		return
	}
	if request.Name == oldName {
		writeJSON(w, 200, map[string]interface{}{"old_name": oldName, "new_name": request.Name, "exact_rule_count": 0, "affected_roles": []interface{}{}, "wildcard_changes": []renameRuleImpact{}})
		return
	}
	if exists, err := h.store.ServiceNameExists(r.Context(), request.Name, svc.ID); err != nil {
		writeError(w, 500, "Could not check service name")
		return
	} else if exists {
		writeError(w, 409, "A service with this API name already exists")
		return
	}
	review, err := inspectServiceRename(r.Context(), h.store, oldName, request.Name)
	if err != nil {
		writeError(w, 500, "Could not inspect role rules")
		return
	}
	writeJSON(w, 200, review)
}

func inspectServiceRename(ctx context.Context, store *config.Store, oldName, newName string) (map[string]interface{}, error) {
	roles, err := store.ListRoles(ctx)
	if err != nil {
		return nil, err
	}
	roleIDs := make([]int64, 0)
	roleNames := make([]string, 0)
	impacts := make([]renameRuleImpact, 0)
	exactRules := 0
	for _, role := range roles {
		roleCount := 0
		for _, rule := range role.Access {
			if rule.ServiceName == oldName {
				exactRules++
				roleCount++
				continue
			}
			oldMatch := rbac.MatchService(rule.ServiceName, oldName)
			newMatch := rbac.MatchService(rule.ServiceName, newName)
			if oldMatch != newMatch && rule.VerbMask != 0 {
				impacts = append(impacts, renameRuleImpact{RoleID: role.ID, RoleName: role.Name, ServiceMatch: rule.ServiceName, Component: rule.Component, VerbMask: rule.VerbMask, OldMatches: oldMatch, NewMatches: newMatch})
				roleCount++
			}
		}
		if roleCount > 0 {
			roleIDs = append(roleIDs, role.ID)
			roleNames = append(roleNames, role.Name)
		}
	}
	return map[string]interface{}{"old_name": oldName, "new_name": newName, "exact_rule_count": exactRules, "affected_roles": map[string]interface{}{"count": len(roleIDs), "ids": roleIDs, "names": roleNames}, "wildcard_changes": impacts, "requires_wildcard_review": len(impacts) > 0}, nil
}

func validateServiceAPIName(name string) error {
	if len(name) < 1 || len(name) > 48 {
		return errors.New("API name must be 1 to 48 characters")
	}
	for i, r := range name {
		valid := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || i > 0 && (r == '_' || r == '-')
		if !valid {
			return errors.New("API name may contain only letters, numbers, dashes, and underscores, and must start with a letter or number")
		}
	}
	if strings.EqualFold(name, "system") {
		return errors.New("API name 'system' is reserved")
	}
	return nil
}
