package handler

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

func TestServiceResourceConfigDefaultsPartialUpdateAndRestore(t *testing.T) {
	env := newTestEnv(t)
	created := env.do(t, http.MethodPost, "/api/v1/system/service", toJSON(t, map[string]interface{}{
		"name": "pooldb", "driver": "sqlite", "dsn": ":memory:",
	}))
	assertStatus(t, created, http.StatusCreated)
	var response map[string]interface{}
	decodeJSON(t, created, &response)
	if response["connected"] != true || response["runtime_config_applied"] != true {
		t.Fatalf("new SQLite service should be connected: %v", response)
	}
	pool := response["pool"].(map[string]interface{})
	timeouts := response["timeouts"].(map[string]interface{})
	if pool["max_open_conns"] != float64(10) || pool["max_idle_conns"] != float64(2) || pool["conn_max_lifetime_seconds"] != float64(300) || pool["conn_max_idle_time_seconds"] != float64(60) {
		t.Fatalf("unexpected pool defaults in response: %v", pool)
	}
	if timeouts["default_query_timeout_seconds"] != float64(30) || timeouts["max_query_timeout_seconds"] != float64(120) || timeouts["connect_timeout_seconds"] != nil {
		t.Fatalf("unexpected timeout defaults in response: %v", timeouts)
	}

	oldConn, _, release, err := env.registry.Acquire("pooldb")
	if err != nil {
		t.Fatal(err)
	}
	pinned, err := oldConn.DB().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer pinned.Close()
	if _, err := pinned.ExecContext(t.Context(), "CREATE TABLE retained (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	update := env.do(t, http.MethodPut, "/api/v1/system/service/pooldb", toJSON(t, map[string]interface{}{
		"pool":     map[string]interface{}{"max_idle_conns": 0},
		"timeouts": map[string]interface{}{"default_query_timeout_seconds": 45},
	}))
	assertStatus(t, update, http.StatusOK)
	updated, err := env.store.GetServiceByName(t.Context(), "pooldb")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Pool.MaxOpenConns != 10 || updated.Pool.MaxIdleConns != 0 || updated.Pool.ConnMaxLifetime != 5*time.Minute || updated.Pool.ConnMaxIdleTime != time.Minute {
		t.Fatalf("partial pool update overwrote omitted fields: %+v", updated.Pool)
	}
	if updated.Timeouts.DefaultQueryTimeout != 45*time.Second || updated.Timeouts.MaxQueryTimeout != 120*time.Second {
		t.Fatalf("partial timeout update overwrote omitted fields: %+v", updated.Timeouts)
	}
	newConn, runtimeCfg, releaseNew, err := env.registry.Acquire("pooldb")
	if err != nil {
		t.Fatal(err)
	}
	if newConn != oldConn || runtimeCfg.MaxIdleConns != 0 || runtimeCfg.Timeouts.DefaultQueryTimeout != 45*time.Second {
		t.Fatalf("pool-only update failed to apply at runtime without replacing connector: connector_same=%v config=%+v", newConn == oldConn, runtimeCfg)
	}
	if _, err := pinned.ExecContext(t.Context(), "INSERT INTO retained(id) VALUES (1)"); err != nil {
		t.Fatalf("in-flight connector did not remain usable: %v", err)
	}
	releaseNew()
	release()

	for name, body := range map[string]interface{}{
		"null pool":          map[string]interface{}{"pool": nil},
		"zero open pool":     map[string]interface{}{"pool": map[string]interface{}{"max_open_conns": 0}},
		"null timeout":       map[string]interface{}{"timeouts": nil},
		"zero query timeout": map[string]interface{}{"timeouts": map[string]interface{}{"default_query_timeout_seconds": 0}},
	} {
		t.Run(name, func(t *testing.T) {
			got := env.do(t, http.MethodPut, "/api/v1/system/service/pooldb", toJSON(t, body))
			assertStatus(t, got, http.StatusBadRequest)
		})
	}
	reset := env.do(t, http.MethodPut, "/api/v1/system/service/pooldb", toJSON(t, map[string]interface{}{"restore_resource_defaults": true}))
	assertStatus(t, reset, http.StatusOK)
	updated, err = env.store.GetServiceByName(t.Context(), "pooldb")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Pool != model.DefaultPoolConfig() || updated.Timeouts != model.DefaultTimeoutConfig("sqlite") {
		t.Fatalf("restore defaults failed: pool=%+v timeouts=%+v", updated.Pool, updated.Timeouts)
	}
}

func TestServiceResourceConfigExplicitValuesAndSecretRedaction(t *testing.T) {
	env := newTestEnv(t)
	body := map[string]interface{}{
		"name": "pgtest", "driver": "postgres", "dsn": "postgres://reader:secret@127.0.0.1:1/app",
		"pool":     map[string]interface{}{"max_open_conns": 4, "max_idle_conns": 1, "conn_max_lifetime_seconds": 90, "conn_max_idle_time_seconds": 15},
		"timeouts": map[string]interface{}{"connect_timeout_seconds": 2, "default_query_timeout_seconds": 8, "max_query_timeout_seconds": 12},
	}
	created := env.do(t, http.MethodPost, "/api/v1/system/service", toJSON(t, body))
	assertStatus(t, created, http.StatusCreated)
	if strings.Contains(created.Body.String(), "reader:secret") || strings.Contains(created.Body.String(), "secret@") {
		t.Fatalf("API response exposed credentials or full DSN: %s", created.Body.String())
	}
	svc, err := env.store.GetServiceByName(t.Context(), "pgtest")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Pool.MaxOpenConns != 4 || svc.Pool.ConnMaxLifetime != 90*time.Second || svc.Timeouts.ConnectTimeout != 2*time.Second || svc.Timeouts.DefaultQueryTimeout != 8*time.Second || svc.Timeouts.MaxQueryTimeout != 12*time.Second {
		t.Fatalf("explicit resource values were not stored as expected: pool=%+v timeouts=%+v", svc.Pool, svc.Timeouts)
	}
	if _, _, _, err := env.registry.Acquire("pgtest"); err == nil {
		t.Fatal("failed PostgreSQL connection unexpectedly registered")
	}

	if err := model.ValidateResourceConfig(svc.Driver, svc.Pool, svc.Timeouts); err != nil {
		t.Fatal(err)
	}
}

func TestFailedConnectionReplacementKeepsPersistedAndActiveConfiguration(t *testing.T) {
	env := newTestEnv(t)
	created := env.do(t, http.MethodPost, "/api/v1/system/service", toJSON(t, map[string]interface{}{"name": "stable", "driver": "sqlite", "dsn": ":memory:"}))
	assertStatus(t, created, http.StatusCreated)
	old, err := env.registry.Get("stable")
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing.db")
	update := env.do(t, http.MethodPut, "/api/v1/system/service/stable", toJSON(t, map[string]interface{}{"dsn": "file:" + missing + "?mode=ro"}))
	assertStatus(t, update, http.StatusUnprocessableEntity)
	if strings.Contains(update.Body.String(), missing) {
		t.Fatalf("connection failure response exposed the DSN path: %s", update.Body.String())
	}
	stored, err := env.store.GetServiceByName(t.Context(), "stable")
	if err != nil {
		t.Fatal(err)
	}
	if stored.DSN != ":memory:" {
		t.Fatalf("failed replacement persisted DSN %q", stored.DSN)
	}
	active, err := env.registry.Get("stable")
	if err != nil || active != old {
		t.Fatalf("failed replacement did not preserve active connector: active=%v err=%v", active, err)
	}
}

func TestLegacyZeroPoolConfigSurvivesUnrelatedSaveUntilExplicitOptIn(t *testing.T) {
	env := newTestEnv(t)
	svc := &model.ServiceConfig{
		Name: "legacyzero", Driver: "sqlite", DSN: ":memory:", IsActive: true,
		Pool:     model.PoolConfig{MaxOpenConns: 0, MaxIdleConns: 0},
		Timeouts: model.DefaultTimeoutConfig("sqlite"), PoolConfigVersion: 0,
	}
	if err := env.store.CreateService(t.Context(), svc); err != nil {
		t.Fatal(err)
	}
	if err := env.registry.Connect(svc.Name, connector.ConfigFromService(svc)); err != nil {
		t.Fatal(err)
	}
	conn, cfg, release, err := env.registry.Acquire(svc.Name)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PoolConfigVersion != 0 || conn.DB().Stats().MaxOpenConnections != 0 {
		t.Fatalf("legacy pool behavior was not retained: cfg=%+v stats=%+v", cfg, conn.DB().Stats())
	}
	release()

	update := env.do(t, http.MethodPut, "/api/v1/system/service/legacyzero", toJSON(t, map[string]interface{}{"label": "legacy remains"}))
	assertStatus(t, update, http.StatusOK)
	stored, err := env.store.GetServiceByName(t.Context(), svc.Name)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Pool.MaxOpenConns != 0 || stored.Pool.MaxIdleConns != 0 || stored.PoolConfigVersion != 0 {
		t.Fatalf("unrelated save rewrote legacy pool settings: %+v version=%d", stored.Pool, stored.PoolConfigVersion)
	}
	var response map[string]interface{}
	decodeJSON(t, update, &response)
	if response["pool"].(map[string]interface{})["legacy_zero_semantics"] != true {
		t.Fatalf("legacy warning state missing from API response: %v", response["pool"])
	}

	poolUpdate := env.do(t, http.MethodPut, "/api/v1/system/service/legacyzero", toJSON(t, map[string]interface{}{"pool": map[string]interface{}{
		"max_open_conns": 10, "max_idle_conns": 0, "conn_max_lifetime_seconds": 300, "conn_max_idle_time_seconds": 60,
	}}))
	assertStatus(t, poolUpdate, http.StatusOK)
	stored, err = env.store.GetServiceByName(t.Context(), svc.Name)
	if err != nil {
		t.Fatal(err)
	}
	if stored.PoolConfigVersion != 1 || stored.Pool.MaxIdleConns != 0 {
		t.Fatalf("explicit pool update did not opt into .6.4 semantics: %+v version=%d", stored.Pool, stored.PoolConfigVersion)
	}
	conn, cfg, release, err = env.registry.Acquire(svc.Name)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if cfg.PoolConfigVersion != 1 || conn.DB().Stats().MaxOpenConnections != 10 {
		t.Fatalf("explicit pool config not applied: config=%+v stats=%+v", cfg, conn.DB().Stats())
	}
}
