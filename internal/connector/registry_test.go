package connector

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/faucetdb/faucet/internal/model"
)

// mockConnector implements Connector for testing without a real database.
type mockConnector struct {
	connected    bool
	disconnected bool
	cfg          ConnectionConfig
	pool         model.PoolConfig
}

// interleavingConnector lets lifecycle tests pause a candidate during Connect
// without sharing the legacy mockConnector's unsynchronized state.
type interleavingConnector struct {
	mockConnector
	mu           sync.Mutex
	closed       bool
	disconnects  int
	blockConnect bool
	connectStart chan struct{}
	connectGate  chan struct{}
	connectErr   error
}

func (c *interleavingConnector) Connect(ConnectionConfig) error {
	if c.blockConnect {
		close(c.connectStart)
		<-c.connectGate
	}
	return c.connectErr
}

func (c *interleavingConnector) Disconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.disconnects++
	return nil
}

func (c *interleavingConnector) lifecycle() (closed bool, disconnects int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed, c.disconnects
}

type mockDatabaseDiscoverer struct {
	*mockConnector
	items         []DatabaseInfo
	connectedOnce bool
}

func (m *mockDatabaseDiscoverer) Connect(cfg ConnectionConfig) error {
	if err := m.mockConnector.Connect(cfg); err != nil {
		return err
	}
	m.connectedOnce = true
	return nil
}

func (m *mockDatabaseDiscoverer) DiscoverDatabases(context.Context) ([]DatabaseInfo, error) {
	return m.items, nil
}

func (m *mockConnector) Connect(cfg ConnectionConfig) error {
	if cfg.DSN == "fail" {
		return fmt.Errorf("mock connect failure")
	}
	m.connected = true
	m.cfg = cfg
	return nil
}
func (m *mockConnector) Disconnect() error {
	m.disconnected = true
	m.connected = false
	return nil
}
func (m *mockConnector) ConfigurePool(pool model.PoolConfig) { m.pool = pool }
func (m *mockConnector) Ping(_ context.Context) error        { return nil }
func (m *mockConnector) DB() *sqlx.DB                        { return nil }
func (m *mockConnector) BeginTx(_ context.Context, _ *sql.TxOptions) (*sqlx.Tx, error) {
	return nil, fmt.Errorf("mock: transactions not supported")
}
func (m *mockConnector) IntrospectSchema(_ context.Context) (*model.Schema, error) {
	return nil, nil
}
func (m *mockConnector) IntrospectTable(_ context.Context, _ string) (*model.TableSchema, error) {
	return nil, nil
}
func (m *mockConnector) GetTableNames(_ context.Context) ([]string, error) { return nil, nil }
func (m *mockConnector) GetStoredProcedures(_ context.Context) ([]model.StoredProcedure, error) {
	return nil, nil
}
func (m *mockConnector) BuildSelect(_ context.Context, _ SelectRequest) (string, []interface{}, error) {
	return "", nil, nil
}
func (m *mockConnector) BuildInsert(_ context.Context, _ InsertRequest) (string, []interface{}, error) {
	return "", nil, nil
}
func (m *mockConnector) BuildUpdate(_ context.Context, _ UpdateRequest) (string, []interface{}, error) {
	return "", nil, nil
}
func (m *mockConnector) BuildDelete(_ context.Context, _ DeleteRequest) (string, []interface{}, error) {
	return "", nil, nil
}
func (m *mockConnector) BuildCount(_ context.Context, _ CountRequest) (string, []interface{}, error) {
	return "", nil, nil
}
func (m *mockConnector) CreateTable(_ context.Context, _ model.TableSchema) error { return nil }
func (m *mockConnector) AlterTable(_ context.Context, _ string, _ []SchemaChange) error {
	return nil
}
func (m *mockConnector) DropTable(_ context.Context, _ string) error { return nil }
func (m *mockConnector) CallProcedure(_ context.Context, _ string, _ map[string]interface{}) ([]map[string]interface{}, error) {
	return nil, nil
}
func (m *mockConnector) DriverName() string                 { return "mock" }
func (m *mockConnector) QuoteIdentifier(name string) string { return `"` + name + `"` }
func (m *mockConnector) SupportsReturning() bool            { return false }
func (m *mockConnector) SupportsUpsert() bool               { return false }
func (m *mockConnector) ParameterPlaceholder(_ int) string  { return "?" }

// ---------------------------------------------------------------------------
// Registry tests
// ---------------------------------------------------------------------------

func TestNewRegistry(t *testing.T) {
	r := NewRegistry()
	if r == nil {
		t.Fatal("NewRegistry() returned nil")
	}
	if len(r.ListServices()) != 0 {
		t.Error("new registry should have no services")
	}
}

func TestRegistryDiscoverDatabasesUsesTemporaryConnector(t *testing.T) {
	r := NewRegistry()
	conn := &mockDatabaseDiscoverer{mockConnector: &mockConnector{}, items: []DatabaseInfo{{Name: "master", IsSystem: true}, {Name: "erp"}}}
	r.RegisterDriver("discover", func() Connector { return conn })
	got, err := r.DiscoverDatabases(context.Background(), ConnectionConfig{Driver: "discover", DSN: "ephemeral"})
	if err != nil {
		t.Fatalf("DiscoverDatabases: %v", err)
	}
	if !conn.connectedOnce || conn.connected || !conn.disconnected || conn.cfg.MaxOpenConns != 1 || conn.cfg.MaxIdleConns != 1 {
		t.Fatalf("temporary connector lifecycle/config incorrect: connected=%v disconnected=%v cfg=%+v", conn.connected, conn.disconnected, conn.cfg)
	}
	if len(r.ListServices()) != 0 {
		t.Fatalf("database discovery registered temporary connector: %v", r.ListServices())
	}
	if len(got) != 2 || got[0].Name != "master" || !got[0].IsSystem || got[1].Name != "erp" {
		t.Fatalf("unexpected discovered databases: %+v", got)
	}
}

func TestRegisterDriver(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	if _, ok := r.factories["mock"]; !ok {
		t.Error("expected mock driver to be registered")
	}
}

func TestConnectAndGet(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	err := r.Connect("test-svc", ConnectionConfig{Driver: "mock", DSN: "test-dsn"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	conn, err := r.Get("test-svc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected non-nil connector")
	}

	mc := conn.(*mockConnector)
	if !mc.connected {
		t.Error("connector should be connected")
	}
	if mc.cfg.DSN != "test-dsn" {
		t.Errorf("expected DSN test-dsn, got %s", mc.cfg.DSN)
	}
}

func TestConnectUnsupportedDriver(t *testing.T) {
	r := NewRegistry()

	err := r.Connect("test-svc", ConnectionConfig{Driver: "unknown"})
	if err == nil {
		t.Fatal("expected error for unsupported driver")
	}
}

func TestConnectFailure(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	err := r.Connect("test-svc", ConnectionConfig{Driver: "mock", DSN: "fail"})
	if err == nil {
		t.Fatal("expected error for connection failure")
	}
}

func TestConnectReplacesExisting(t *testing.T) {
	r := NewRegistry()
	var first *mockConnector
	r.RegisterDriver("mock", func() Connector {
		mc := &mockConnector{}
		if first == nil {
			first = mc
		}
		return mc
	})

	r.Connect("svc", ConnectionConfig{Driver: "mock", DSN: "dsn1"})
	r.Connect("svc", ConnectionConfig{Driver: "mock", DSN: "dsn2"})

	if !first.disconnected {
		t.Error("first connector should have been disconnected on replacement")
	}

	conn, _ := r.Get("svc")
	mc := conn.(*mockConnector)
	if mc.cfg.DSN != "dsn2" {
		t.Errorf("expected DSN dsn2 after replacement, got %s", mc.cfg.DSN)
	}
}

func TestRegistryReplacementDefersOldConnectorCloseUntilLeaseRelease(t *testing.T) {
	r := NewRegistry()
	var created []*mockConnector
	r.RegisterDriver("mock", func() Connector { c := &mockConnector{}; created = append(created, c); return c })
	if err := r.Connect("svc", ConnectionConfig{Driver: "mock", DSN: "old"}); err != nil {
		t.Fatal(err)
	}
	old := created[0]
	ctx, cfg, release, err := r.AcquireContext(context.Background(), "svc")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := r.GetContext(ctx, "svc"); err != nil || got != old {
		t.Fatalf("lease lookup got %v, %v", got, err)
	}

	nextCfg := ConnectionConfig{Driver: "mock", DSN: "new"}
	candidate, err := r.Prepare(nextCfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CommitServiceConfig("svc", "svc", nextCfg, candidate, true, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if old.disconnected {
		t.Fatal("replacement closed connector with an active query lease")
	}
	if got, err := r.Get("svc"); err != nil || got == old {
		t.Fatalf("new connector not active: %v, %v", got, err)
	}
	if cfg.DSN != "old" {
		t.Fatalf("leased config changed: %+v", cfg)
	}
	release()
	if !old.disconnected {
		t.Fatal("retired connector not closed after the last lease")
	}
}

func TestRegistryPoolUpdateAppliesWithoutReplacingConnector(t *testing.T) {
	r := NewRegistry()
	var current *mockConnector
	r.RegisterDriver("mock", func() Connector { current = &mockConnector{}; return current })
	initial := ConnectionConfig{Driver: "mock", DSN: "same", MaxOpenConns: 10, MaxIdleConns: 2, PoolConfigVersion: 1}
	if err := r.Connect("svc", initial); err != nil {
		t.Fatal(err)
	}
	updated := initial
	updated.MaxOpenConns, updated.MaxIdleConns = 7, 0
	called := false
	if err := r.CommitServiceConfig("svc", "svc", updated, nil, true, func() error { called = true; return nil }); err != nil {
		t.Fatal(err)
	}
	got, cfg, release, err := r.Acquire("svc")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if got != current || current.disconnected {
		t.Fatal("pool-only update replaced or disconnected the active connector")
	}
	if !called || cfg.MaxOpenConns != 7 || cfg.MaxIdleConns != 0 || current.pool.MaxOpenConns != 7 || current.pool.MaxIdleConns != 0 {
		t.Fatalf("runtime pool update mismatch: save=%v config=%+v pool=%+v", called, cfg, current.pool)
	}
}

func TestRegistrySaveFailurePreservesActiveConnector(t *testing.T) {
	r := NewRegistry()
	var created []*mockConnector
	r.RegisterDriver("mock", func() Connector { c := &mockConnector{}; created = append(created, c); return c })
	if err := r.Connect("svc", ConnectionConfig{Driver: "mock", DSN: "old"}); err != nil {
		t.Fatal(err)
	}
	old := created[0]
	candidate, err := r.Prepare(ConnectionConfig{Driver: "mock", DSN: "new"})
	if err != nil {
		t.Fatal(err)
	}
	saveErr := fmt.Errorf("save failed")
	if err := r.CommitServiceConfig("svc", "svc", ConnectionConfig{Driver: "mock", DSN: "new"}, candidate, true, func() error { return saveErr }); err != saveErr {
		t.Fatalf("CommitServiceConfig error=%v, want %v", err, saveErr)
	}
	got, err := r.Get("svc")
	if err != nil || got != old || old.disconnected {
		t.Fatalf("old connector was not preserved after save failure: %v %v", got, err)
	}
	if !created[1].disconnected {
		t.Fatal("unused candidate connector was not closed")
	}
}

func TestRegistryInterleavedPreparationPauseDeleteDrainsLease(t *testing.T) {
	r := NewRegistry()
	var factoryMu sync.Mutex
	var created []*interleavingConnector
	candidateReady := make(chan *interleavingConnector, 1)
	r.RegisterDriver("controlled", func() Connector {
		factoryMu.Lock()
		defer factoryMu.Unlock()
		c := &interleavingConnector{}
		if len(created) == 1 {
			c.blockConnect = true
			c.connectStart = make(chan struct{})
			c.connectGate = make(chan struct{})
			candidateReady <- c
		}
		created = append(created, c)
		return c
	})

	if err := r.Connect("svc", ConnectionConfig{Driver: "controlled", DSN: "old"}); err != nil {
		t.Fatal(err)
	}
	old := created[0]
	_, _, oldRelease, err := r.Acquire("svc")
	if err != nil {
		t.Fatal(err)
	}
	defer oldRelease()

	connectDone := make(chan error, 1)
	go func() {
		connectDone <- r.Connect("svc", ConnectionConfig{Driver: "controlled", DSN: "candidate"})
	}()
	var candidate *interleavingConnector
	select {
	case candidate = <-candidateReady:
	case <-time.After(5 * time.Second):
		t.Fatal("candidate factory did not run")
	}
	select {
	case <-candidate.connectStart:
	case <-time.After(5 * time.Second):
		t.Fatal("candidate Connect did not reach the controlled barrier")
	}

	// A pause while replacement validation is blocked invalidates the candidate.
	// The old connection leaves the registry but remains open for its lease.
	r.Pause("svc")
	if r.IsConnected("svc") {
		t.Fatal("paused service remained registered before the prepared candidate committed")
	}
	if closed, _ := old.lifecycle(); closed {
		t.Fatal("pause closed a connector that still had an active lease")
	}

	close(candidate.connectGate)
	if err := <-connectDone; err != nil {
		t.Fatalf("superseded candidate Connect: %v", err)
	}
	if state := r.State("svc"); !state.Paused || state.Connected {
		t.Fatalf("slow connect undid pause: %+v", state)
	}
	if closed, count := candidate.lifecycle(); !closed || count != 1 {
		t.Fatalf("superseded candidate was not disposed once: closed=%v disconnects=%d", closed, count)
	}
	if closed, _ := old.lifecycle(); closed {
		t.Fatal("pause closed the old connector before its lease released")
	}
	// Releasing the last old lease closes the retired pool exactly once.
	oldRelease()
	if closed, count := old.lifecycle(); !closed || count != 1 {
		t.Fatalf("last old lease did not close retired connector once: closed=%v disconnects=%d", closed, count)
	}

	if err := r.Connect("svc", ConnectionConfig{Driver: "controlled", DSN: "resumed"}); err != nil {
		t.Fatalf("resume service: %v", err)
	}
	conn, _, releaseAgain, err := r.Acquire("svc")
	if err != nil || conn == candidate {
		t.Fatalf("resumed candidate not available: conn=%v err=%v", conn, err)
	}
	resumed := conn.(*interleavingConnector)
	if err := r.CommitServiceConfig("svc", "svc", ConnectionConfig{Driver: "controlled", DSN: "resumed"}, nil, false, nil); err != nil {
		t.Fatalf("delete service: %v", err)
	}
	if r.IsConnected("svc") {
		t.Fatal("deleted service remained registered")
	}
	if closed, count := resumed.lifecycle(); closed || count != 0 {
		t.Fatalf("delete closed candidate with a live lease: closed=%v disconnects=%d", closed, count)
	}
	releaseAgain()
	if closed, count := resumed.lifecycle(); !closed || count != 1 {
		t.Fatalf("last lease did not close deleted candidate once: closed=%v disconnects=%d", closed, count)
	}
}

func TestRegistryFailedReplacementDropsStaleActiveConnector(t *testing.T) {
	r := NewRegistry()
	var factoryMu sync.Mutex
	var created []*interleavingConnector
	r.RegisterDriver("controlled", func() Connector {
		factoryMu.Lock()
		defer factoryMu.Unlock()
		c := &interleavingConnector{}
		if len(created) == 1 {
			c.connectErr = fmt.Errorf("candidate failed")
		}
		created = append(created, c)
		return c
	})
	if err := r.Connect("svc", ConnectionConfig{Driver: "controlled", DSN: "old"}); err != nil {
		t.Fatal(err)
	}
	old := created[0]
	if err := r.Connect("svc", ConnectionConfig{Driver: "controlled", DSN: "failed-candidate"}); err == nil {
		t.Fatal("expected failed candidate to be rejected")
	}
	_, err := r.Get("svc")
	if !errors.Is(err, ErrServiceNotConnected) {
		t.Fatalf("failed candidate should fail closed, got error %v", err)
	}
	if closed, count := old.lifecycle(); !closed || count != 1 {
		t.Fatalf("stale active connector was not disposed: closed=%v disconnects=%d", closed, count)
	}
	if closed, count := created[1].lifecycle(); !closed || count != 1 {
		t.Fatalf("failed candidate was not disposed once: closed=%v disconnects=%d", closed, count)
	}
}

func TestPoolConfigFromServiceDistinguishesLegacyAndExplicitZero(t *testing.T) {
	legacy := &model.ServiceConfig{Pool: model.PoolConfig{MaxOpenConns: 0, MaxIdleConns: 0}, PoolConfigVersion: 0}
	legacyCfg := ConfigFromService(legacy)
	legacyPool := PoolFromConnectionConfig(legacyCfg)
	if legacyPool.MaxOpenConns != 0 || legacyPool.MaxIdleConns != -1 {
		t.Fatalf("legacy zeros should retain old database/sql defaults: %+v", legacyPool)
	}
	explicit := &model.ServiceConfig{Pool: model.PoolConfig{MaxOpenConns: 10, MaxIdleConns: 0}, PoolConfigVersion: 1}
	explicitPool := PoolFromConnectionConfig(ConfigFromService(explicit))
	if explicitPool.MaxOpenConns != 10 || explicitPool.MaxIdleConns != 0 {
		t.Fatalf("explicit .6.4 zero must disable idle retention: %+v", explicitPool)
	}
}

func TestGetNotFound(t *testing.T) {
	r := NewRegistry()

	_, err := r.Get("nonexistent")
	if err == nil {
		t.Fatal("expected error for nonexistent service")
	}
}

func TestDisconnect(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	r.Connect("svc", ConnectionConfig{Driver: "mock", DSN: "dsn"})
	err := r.Disconnect("svc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err = r.Get("svc")
	if err == nil {
		t.Error("expected error after disconnect")
	}
}

func TestDisconnectNotFound(t *testing.T) {
	r := NewRegistry()

	err := r.Disconnect("nonexistent")
	if err == nil {
		t.Fatal("expected error for disconnecting nonexistent service")
	}
}

func TestCloseAll(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	r.Connect("svc1", ConnectionConfig{Driver: "mock", DSN: "dsn1"})
	r.Connect("svc2", ConnectionConfig{Driver: "mock", DSN: "dsn2"})

	r.CloseAll()

	if len(r.ListServices()) != 0 {
		t.Error("expected no services after CloseAll")
	}
}

func TestListServices(t *testing.T) {
	r := NewRegistry()
	r.RegisterDriver("mock", func() Connector { return &mockConnector{} })

	r.Connect("alpha", ConnectionConfig{Driver: "mock", DSN: "dsn"})
	r.Connect("beta", ConnectionConfig{Driver: "mock", DSN: "dsn"})

	services := r.ListServices()
	sort.Strings(services)

	if len(services) != 2 {
		t.Fatalf("expected 2 services, got %d", len(services))
	}
	if services[0] != "alpha" || services[1] != "beta" {
		t.Errorf("expected [alpha beta], got %v", services)
	}
}
