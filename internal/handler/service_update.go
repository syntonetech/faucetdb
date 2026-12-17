package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
	"github.com/go-chi/chi/v5"
)

// UpdateService applies an admin edit as a single persisted/runtime change.
func (h *SystemHandler) UpdateService(w http.ResponseWriter, r *http.Request) {
	h.serviceConfigMu.Lock()
	defer h.serviceConfigMu.Unlock()
	oldName := chi.URLParam(r, "serviceName")
	existing, err := h.store.GetServiceByName(r.Context(), oldName)
	if err != nil {
		if errors.Is(err, config.ErrNotFound) {
			writeError(w, http.StatusNotFound, "Service not found: "+oldName)
			return
		}
		writeError(w, http.StatusInternalServerError, "Failed to get service")
		return
	}
	var request struct {
		model.ServiceConfig
		ConfirmNamePatternImpact bool            `json:"confirm_name_pattern_impact"`
		RestoreResourceDefaults  bool            `json:"restore_resource_defaults"`
		Pool                     json.RawMessage `json:"pool"`
		Timeouts                 json.RawMessage `json:"timeouts"`
	}
	present, err := readJSONFields(r, &request)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}
	updates := request.ServiceConfig
	newName := oldName
	if present["name"] {
		newName = updates.Name
		if err := validateServiceAPIName(newName); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if newName != oldName {
			exists, checkErr := h.store.ServiceNameExists(r.Context(), newName, existing.ID)
			if checkErr != nil {
				writeError(w, http.StatusInternalServerError, "Could not check API name")
				return
			}
			if exists {
				writeError(w, http.StatusConflict, "A service with this API name already exists")
				return
			}
		}
	}
	var renameReview map[string]interface{}
	if newName != oldName {
		renameReview, err = inspectServiceRename(r.Context(), h.store, oldName, newName)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "Could not inspect role rules")
			return
		}
		if impacts, _ := renameReview["wildcard_changes"].([]renameRuleImpact); len(impacts) > 0 && !request.ConfirmNamePatternImpact {
			writeJSON(w, http.StatusConflict, map[string]interface{}{"error": "API name change affects service-pattern permissions; review and explicitly confirm the displayed changes", "rename_preview": renameReview})
			return
		}
	}

	previous := *existing
	if updates.Label != "" {
		existing.Label = updates.Label
	}
	if present["description"] {
		existing.Description, err = normalizeAdminDescription(updates.Description)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if updates.Driver != "" {
		existing.Driver = updates.Driver
	}
	if updates.DSN == "" && updates.Connection != nil {
		if updates.Driver == "" {
			updates.Driver = existing.Driver
		}
		existingDSN := ""
		if previous.Driver == existing.Driver {
			existingDSN = previous.DSN
		}
		if err := resolveDSN(&updates, existingDSN); err != nil {
			writeError(w, http.StatusBadRequest, "Invalid connection details: "+err.Error())
			return
		}
	}
	if updates.Driver != "" && updates.Driver != previous.Driver && updates.DSN == "" && updates.Connection == nil {
		writeError(w, http.StatusBadRequest, "Provide connection details when changing the database driver")
		return
	}
	if updates.DSN != "" {
		existing.DSN = connector.SanitizeDSN(existing.Driver, updates.DSN)
	} else if updates.Connection != nil {
		existing.DSN = connector.SanitizeDSN(existing.Driver, updates.DSN)
	}
	if updates.PrivateKeyPath != "" || present["private_key_path"] {
		existing.PrivateKeyPath = updates.PrivateKeyPath
	}
	if updates.Schema != "" || present["schema"] {
		existing.Schema = updates.Schema
	}
	existing.Name = newName
	if present["read_only"] {
		existing.ReadOnly = updates.ReadOnly
	}
	if present["raw_sql_allowed"] {
		existing.RawSQL = updates.RawSQL
	}
	if present["is_active"] {
		existing.IsActive = updates.IsActive
	}

	if request.RestoreResourceDefaults {
		if len(request.Pool) != 0 || len(request.Timeouts) != 0 {
			writeError(w, http.StatusBadRequest, "Do not submit pool or timeouts when restoring recommended defaults")
			return
		}
		existing.Pool = model.DefaultPoolConfig()
		existing.Timeouts = model.DefaultTimeoutConfig(existing.Driver)
		existing.PoolConfigVersion = 1
	} else {
		if existing.Pool, err = parsePoolConfig(request.Pool, existing.Pool); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if existing.Timeouts, err = parseTimeoutConfig(request.Timeouts, existing.Timeouts); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(request.Pool) > 0 {
			existing.PoolConfigVersion = 1
		}
		if existing.Driver != previous.Driver && len(request.Timeouts) == 0 {
			// Connection timeout support differs by driver; preserve query limits.
			existing.Timeouts.ConnectTimeout = model.DefaultTimeoutConfig(existing.Driver).ConnectTimeout
		}
	}
	validationPool := existing.Pool
	if existing.PoolConfigVersion == 0 && len(request.Pool) == 0 && !request.RestoreResourceDefaults {
		// Preserve legacy zero-value behavior on unrelated edits; admins can
		// opt into explicit .6.4 semantics by submitting pool values or reset.
		validationPool = model.DefaultPoolConfig()
	}
	if err := model.ValidateResourceConfig(existing.Driver, validationPool, existing.Timeouts); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	connectionChanged := previous.Driver != existing.Driver || previous.DSN != existing.DSN || previous.PrivateKeyPath != existing.PrivateKeyPath || previous.Schema != existing.Schema || previous.Timeouts.ConnectTimeout != existing.Timeouts.ConnectTimeout
	var candidate connector.Connector
	var connectErr error
	needsNewConnection := (!previous.IsActive && existing.IsActive) || connectionChanged
	if existing.IsActive && needsNewConnection {
		connectErr = checkSQLiteFile(existing)
		if connectErr == nil {
			candidate, connectErr = h.registry.Prepare(connector.ConfigFromService(existing))
		}
		if connectErr != nil && !present["connection"] {
			// Keep the established raw-DSN update contract: callers that submit a
			// DSN get a validation error and the saved/runtime configuration stays
			// untouched. The admin UI's structured connection editor records the
			// attempted settings and fails closed, matching service lifecycle state.
			writeError(w, http.StatusUnprocessableEntity, "Could not validate the updated database connection; the saved and active configuration is unchanged")
			return
		}
	}
	var save func() error
	if newName != oldName {
		save = func() error { return h.store.UpdateServiceAndRename(r.Context(), existing, oldName) }
	} else {
		save = func() error { return h.store.UpdateService(r.Context(), existing) }
	}
	if err := h.registry.CommitServiceConfigWithError(oldName, newName, connector.ConfigFromService(existing), candidate, existing.IsActive, connectErr, save); err != nil {
		if newName != oldName {
			writeError(w, http.StatusConflict, "Could not save service configuration and name change")
		} else {
			writeError(w, http.StatusInternalServerError, "Could not save service configuration")
		}
		return
	}
	if !existing.IsActive {
		// Persisting an inactive service removes it from the active registry;
		// retain an explicit paused state so REST and MCP report 503 rather than
		// treating the configured service as missing.
		h.registry.Pause(newName)
	}
	if newName != oldName {
		principal := rbac.PrincipalFromContext(r.Context())
		adminID := int64(0)
		if principal != nil {
			adminID = principal.AdminID
		}
		roleCount, ruleCount := 0, 0
		if affected, ok := renameReview["affected_roles"].(map[string]interface{}); ok {
			roleCount, _ = affected["count"].(int)
		}
		if count, ok := renameReview["exact_rule_count"].(int); ok {
			ruleCount = count
		}
		slog.Default().Info("admin service API name change", "admin_id", adminID, "service_id", existing.ID, "old_api_name", oldName, "new_api_name", newName, "affected_role_count", roleCount, "exact_rule_count", ruleCount, "result", "succeeded")
	}
	resp := h.serviceToMap(existing)
	if connectErr != nil {
		resp["connection_warning"] = "Service updated but reconnection failed: " + connectErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}
