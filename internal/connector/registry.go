package connector

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Factory creates a connector instance.
type Factory func() Connector

// Registry lookup errors let callers distinguish a missing service from one
// that is deliberately paused or failed to connect.
var (
	ErrServiceNotFound     = errors.New("service not found")
	ErrServicePaused       = errors.New("service is paused")
	ErrServiceNotConnected = errors.New("service is not connected")
)

// ServiceState describes a service's live connection state.
type ServiceState struct {
	Connected bool
	Paused    bool
	Error     string
}

type registryEntry struct {
	conn     Connector
	config   ConnectionConfig
	leases   int
	retired  bool
	disposed bool
}

// Registry manages connector factories and active per-service connections.
// Entries are leased for the duration of each HTTP/MCP request so replacement
// can stop new work on an old pool without interrupting work already using it.
type Registry struct {
	mu        sync.RWMutex
	factories map[string]Factory
	active    map[string]*registryEntry
	paused    map[string]bool
	failed    map[string]string
	gen       map[string]uint64
}

type serviceLeaseKey struct{}

type serviceLease struct {
	registry *Registry
	name     string
	conn     Connector
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		factories: make(map[string]Factory),
		active:    make(map[string]*registryEntry),
		paused:    make(map[string]bool),
		failed:    make(map[string]string),
		gen:       make(map[string]uint64),
	}
}

// RegisterDriver registers a connector factory.
func (r *Registry) RegisterDriver(driver string, factory Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.factories[driver] = factory
}

// Prepare creates and validates a connector without changing the active
// registry. It is used by administrative updates to verify a replacement
// before persisting it.
func (r *Registry) Prepare(cfg ConnectionConfig) (Connector, error) {
	r.mu.RLock()
	factory, ok := r.factories[cfg.Driver]
	available := r.availableDriversLocked()
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s (available: %v)", cfg.Driver, available)
	}
	conn := factory()
	if err := conn.Connect(cfg); err != nil {
		_ = conn.Disconnect()
		return nil, fmt.Errorf("database connection could not be established")
	}
	return conn, nil
}

// Connect prepares and installs a connector. A failed replacement removes the
// old connector so requests cannot silently continue against a stale database
// after a configuration edit. Generation checks prevent a slow connection
// attempt from undoing a later pause, delete, or edit.
func (r *Registry) Connect(serviceName string, cfg ConnectionConfig) error {
	r.mu.Lock()
	r.gen[serviceName]++
	generation := r.gen[serviceName]
	r.mu.Unlock()

	conn, err := r.Prepare(cfg)

	r.mu.Lock()
	if r.gen[serviceName] != generation {
		r.mu.Unlock()
		if conn != nil {
			_ = conn.Disconnect()
		}
		return err
	}
	if err != nil {
		dispose := r.failLocked(serviceName, err)
		r.mu.Unlock()
		if dispose != nil {
			_ = dispose.Disconnect()
		}
		return fmt.Errorf("failed to connect service %q: %w", serviceName, err)
	}
	old := r.active[serviceName]
	r.active[serviceName] = &registryEntry{conn: conn, config: cfg}
	delete(r.paused, serviceName)
	delete(r.failed, serviceName)
	dispose := retireEntry(old)
	r.mu.Unlock()
	if dispose != nil {
		_ = dispose.Disconnect()
	}
	return nil
}

// CommitServiceConfig runs save while preventing conflicting registry edits,
// then applies the matching runtime change under the same lock. save must be a
// short local persistence operation; no database network calls belong in it.
func (r *Registry) CommitServiceConfig(oldName, newName string, cfg ConnectionConfig, candidate Connector, active bool, save func() error) error {
	return r.CommitServiceConfigWithError(oldName, newName, cfg, candidate, active, nil, save)
}

// CommitServiceConfigWithError persists a service change and applies its
// matching runtime state while holding the registry lock. connectErr records
// a failed attempt for an otherwise active service and removes any old pool.
func (r *Registry) CommitServiceConfigWithError(oldName, newName string, cfg ConnectionConfig, candidate Connector, active bool, connectErr error, save func() error) error {
	r.mu.Lock()
	if newName != oldName {
		if _, exists := r.active[newName]; exists {
			r.mu.Unlock()
			if candidate != nil {
				_ = candidate.Disconnect()
			}
			return fmt.Errorf("service %q is already active", newName)
		}
	}
	if connectErr != nil && candidate != nil {
		r.mu.Unlock()
		_ = candidate.Disconnect()
		return errors.New("candidate connector cannot be supplied with a connection error")
	}
	if save != nil {
		if err := save(); err != nil {
			r.mu.Unlock()
			if candidate != nil {
				_ = candidate.Disconnect()
			}
			return err
		}
	}

	r.gen[oldName]++
	if newName != oldName {
		r.gen[newName]++
		delete(r.paused, oldName)
		delete(r.failed, oldName)
	}
	old := r.active[oldName]
	var dispose Connector
	switch {
	case !active:
		delete(r.active, oldName)
		delete(r.paused, oldName)
		delete(r.failed, oldName)
		dispose = retireEntry(old)
	case connectErr != nil:
		delete(r.active, oldName)
		delete(r.paused, oldName)
		r.failed[newName] = connectErr.Error()
		dispose = retireEntry(old)
	case candidate != nil:
		delete(r.active, oldName)
		r.active[newName] = &registryEntry{conn: candidate, config: cfg}
		delete(r.paused, newName)
		delete(r.failed, newName)
		dispose = retireEntry(old)
	case old != nil:
		if newName != oldName {
			delete(r.active, oldName)
			r.active[newName] = old
		}
		old.config = cfg
		if poolConfigurer, ok := old.conn.(PoolConfigurer); ok {
			poolConfigurer.ConfigurePool(PoolFromConnectionConfig(cfg))
		}
	}
	r.mu.Unlock()
	if dispose != nil {
		_ = dispose.Disconnect()
	}
	return nil
}

// Get returns the active connector without a lease. It is retained for
// single-threaded CLI paths and tests; request handlers should use Acquire or
// GetContext so a live replacement cannot close a pool they are using.
func (r *Registry) Get(serviceName string) (Connector, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.active[serviceName]
	if !ok {
		return nil, r.serviceStateErrorLocked(serviceName)
	}
	return entry.conn, nil
}

func (r *Registry) serviceStateErrorLocked(serviceName string) error {
	if r.paused[serviceName] {
		return fmt.Errorf("service %q: %w", serviceName, ErrServicePaused)
	}
	if msg, ok := r.failed[serviceName]; ok {
		return fmt.Errorf("service %q: %w: %s", serviceName, ErrServiceNotConnected, msg)
	}
	return fmt.Errorf("service %q not found (available: %v): %w", serviceName, r.activeServicesLocked(), ErrServiceNotFound)
}

// Acquire returns a connector, its effective config, and a release function.
// Release is safe to call once and retires old pools only after the last
// request holding a lease completes.
func (r *Registry) Acquire(serviceName string) (Connector, ConnectionConfig, func(), error) {
	r.mu.Lock()
	entry, ok := r.active[serviceName]
	if !ok {
		err := r.serviceStateErrorLocked(serviceName)
		r.mu.Unlock()
		return nil, ConnectionConfig{}, nil, err
	}
	entry.leases++
	cfg := entry.config
	conn := entry.conn
	r.mu.Unlock()

	var once sync.Once
	release := func() {
		once.Do(func() {
			r.mu.Lock()
			entry.leases--
			dispose := Connector(nil)
			if entry.retired && entry.leases == 0 && !entry.disposed {
				entry.disposed = true
				dispose = entry.conn
			}
			r.mu.Unlock()
			if dispose != nil {
				_ = dispose.Disconnect()
			}
		})
	}
	return conn, cfg, release, nil
}

// AcquireContext also associates the lease with ctx so nested handlers use the
// same connector instead of acquiring a second one.
func (r *Registry) AcquireContext(ctx context.Context, serviceName string) (context.Context, ConnectionConfig, func(), error) {
	conn, cfg, release, err := r.Acquire(serviceName)
	if err != nil {
		return ctx, ConnectionConfig{}, nil, err
	}
	// Keep the connector value in context so a concurrent rename does not
	// change the service lookup for this request.
	lease := &serviceLease{registry: r, name: serviceName, conn: conn}
	return context.WithValue(ctx, serviceLeaseKey{}, lease), cfg, release, nil
}

// GetContext uses a connector lease already attached to ctx when present.
func (r *Registry) GetContext(ctx context.Context, serviceName string) (Connector, error) {
	if lease, ok := ctx.Value(serviceLeaseKey{}).(*serviceLease); ok && lease.registry == r && lease.name == serviceName && lease.conn != nil {
		return lease.conn, nil
	}
	return r.Get(serviceName)
}

// IsConnected reports whether a service currently has an active connector.
func (r *Registry) IsConnected(serviceName string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.active[serviceName] != nil
}

// State reports whether a service is connected, paused, or in a failed state.
func (r *Registry) State(serviceName string) ServiceState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return ServiceState{
		Connected: r.active[serviceName] != nil,
		Paused:    r.paused[serviceName],
		Error:     r.failed[serviceName],
	}
}

// Fail removes an active connection and remembers the latest connection
// failure. Existing request leases are allowed to finish before the pool is
// closed.
func (r *Registry) Fail(serviceName string, err error) {
	if err == nil {
		return
	}
	r.mu.Lock()
	r.gen[serviceName]++
	dispose := r.failLocked(serviceName, err)
	r.mu.Unlock()
	if dispose != nil {
		_ = dispose.Disconnect()
	}
}

func (r *Registry) failLocked(serviceName string, err error) Connector {
	entry := r.active[serviceName]
	delete(r.active, serviceName)
	delete(r.paused, serviceName)
	r.failed[serviceName] = err.Error()
	return retireEntry(entry)
}

// Pause disconnects a service and marks it unavailable until it is connected
// again. Active request leases are allowed to finish.
func (r *Registry) Pause(serviceName string) {
	r.mu.Lock()
	r.gen[serviceName]++
	entry := r.active[serviceName]
	delete(r.active, serviceName)
	delete(r.failed, serviceName)
	r.paused[serviceName] = true
	dispose := retireEntry(entry)
	r.mu.Unlock()
	if dispose != nil {
		_ = dispose.Disconnect()
	}
}

// Failures returns a copy of remembered connection errors for health reporting.
func (r *Registry) Failures() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	copy := make(map[string]string, len(r.failed))
	for name, message := range r.failed {
		copy[name] = message
	}
	return copy
}

// Disconnect removes a connector. Leased requests are allowed to finish.
func (r *Registry) Disconnect(serviceName string) error {
	r.mu.Lock()
	entry, ok := r.active[serviceName]
	if !ok {
		r.gen[serviceName]++
		delete(r.paused, serviceName)
		delete(r.failed, serviceName)
		r.mu.Unlock()
		return fmt.Errorf("service %q not found", serviceName)
	}
	r.gen[serviceName]++
	delete(r.active, serviceName)
	delete(r.paused, serviceName)
	delete(r.failed, serviceName)
	dispose := retireEntry(entry)
	r.mu.Unlock()
	if dispose != nil {
		return dispose.Disconnect()
	}
	return nil
}

// CloseAll retires all connectors without interrupting leased operations.
func (r *Registry) CloseAll() {
	r.mu.Lock()
	var dispose []Connector
	for name := range r.gen {
		r.gen[name]++
	}
	for name, entry := range r.active {
		delete(r.active, name)
		if conn := retireEntry(entry); conn != nil {
			dispose = append(dispose, conn)
		}
	}
	for name := range r.paused {
		delete(r.paused, name)
	}
	for name := range r.failed {
		delete(r.failed, name)
	}
	r.mu.Unlock()
	for _, conn := range dispose {
		_ = conn.Disconnect()
	}
}

func retireEntry(entry *registryEntry) Connector {
	if entry == nil {
		return nil
	}
	entry.retired = true
	if entry.leases == 0 && !entry.disposed {
		entry.disposed = true
		return entry.conn
	}
	return nil
}

// ListServices returns active service names.
func (r *Registry) ListServices() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.activeServicesLocked()
}

// Drivers returns sorted registered driver names.
func (r *Registry) Drivers() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	drivers := r.availableDriversLocked()
	sort.Strings(drivers)
	return drivers
}

func (r *Registry) availableDriversLocked() []string {
	drivers := make([]string, 0, len(r.factories))
	for driver := range r.factories {
		drivers = append(drivers, driver)
	}
	return drivers
}

func (r *Registry) activeServicesLocked() []string {
	names := make([]string, 0, len(r.active))
	for name := range r.active {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ProbeResult describes a successful trial connection.
type ProbeResult struct {
	Tables []string
}

// Probe opens a temporary connector, verifies it, lists tables, then closes it.
func (r *Registry) Probe(ctx context.Context, cfg ConnectionConfig) (*ProbeResult, error) {
	r.mu.RLock()
	factory, ok := r.factories[cfg.Driver]
	available := r.availableDriversLocked()
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported driver: %s (available: %v)", cfg.Driver, available)
	}

	type outcome struct {
		result *ProbeResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		conn := factory()
		cfg.MaxOpenConns, cfg.MaxIdleConns = 1, 1
		if err := conn.Connect(cfg); err != nil {
			_ = conn.Disconnect()
			done <- outcome{err: errors.New("database connection could not be established")}
			return
		}
		defer conn.Disconnect()
		if err := conn.Ping(ctx); err != nil {
			done <- outcome{err: errors.New("database did not respond to the connection test")}
			return
		}
		tables, err := conn.GetTableNames(ctx)
		if err != nil {
			done <- outcome{err: errors.New("connected, but listing tables failed")}
			return
		}
		done <- outcome{result: &ProbeResult{Tables: tables}}
	}()
	select {
	case result := <-done:
		return result.result, result.err
	case <-ctx.Done():
		return nil, errors.New("timed out waiting for the database to respond")
	}
}

// DiscoverDatabases uses a temporary one-connection pool and closes it after
// listing databases visible to the configured login.
func (r *Registry) DiscoverDatabases(ctx context.Context, cfg ConnectionConfig) ([]DatabaseInfo, error) {
	r.mu.RLock()
	factory, ok := r.factories[cfg.Driver]
	r.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("unsupported driver %q", cfg.Driver)
	}
	conn := factory()
	discoverer, ok := conn.(DatabaseDiscoverer)
	if !ok {
		return nil, fmt.Errorf("database discovery is not supported for driver %q", cfg.Driver)
	}
	cfg.MaxOpenConns, cfg.MaxIdleConns = 1, 1
	if err := conn.Connect(cfg); err != nil {
		_ = conn.Disconnect()
		return nil, errors.New("database connection could not be established")
	}
	defer conn.Disconnect()
	return discoverer.DiscoverDatabases(ctx)
}

// Rename moves an active connector without reconnecting it.
func (r *Registry) Rename(oldName, newName string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.active[oldName]
	if !ok {
		return false, nil
	}
	if _, exists := r.active[newName]; exists {
		return false, fmt.Errorf("service %q is already active", newName)
	}
	r.gen[oldName]++
	r.gen[newName]++
	delete(r.active, oldName)
	r.active[newName] = entry
	if r.paused[oldName] {
		delete(r.paused, oldName)
		r.paused[newName] = true
	}
	if message, ok := r.failed[oldName]; ok {
		delete(r.failed, oldName)
		r.failed[newName] = message
	}
	return true, nil
}
