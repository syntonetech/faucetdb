package model

import (
	"errors"
	"fmt"
	"time"
)

// ServiceConfig holds the configuration for a database service connection.
// Each service maps to one database and is exposed as an API namespace.
type ServiceConfig struct {
	ID                int64         `json:"id" db:"id"`
	Name              string        `json:"name" db:"name"`
	Label             string        `json:"label" db:"label"`
	Description       string        `json:"description" db:"description"`
	Driver            string        `json:"driver" db:"driver"`     // postgres, mysql, mssql, oracle, snowflake, sqlite
	DSN               string        `json:"dsn,omitempty" db:"dsn"` // Accepted on input; omitted in list responses via serviceToMap
	PrivateKeyPath    string        `json:"private_key_path,omitempty" db:"private_key_path"`
	Schema            string        `json:"schema" db:"schema_name"`
	ReadOnly          bool          `json:"read_only" db:"read_only"`
	RawSQL            bool          `json:"raw_sql_allowed" db:"raw_sql_allowed"`
	IsActive          bool          `json:"is_active" db:"is_active"`
	SchemaLock        string        `json:"schema_lock" db:"schema_lock"`
	Pool              PoolConfig    `json:"pool"`
	Timeouts          TimeoutConfig `json:"timeouts"`
	PoolConfigVersion int           `json:"-" db:"pool_config_version"`
	// Connection holds individual connection fields (host, port, user, ...).
	// It is an input-only alternative to DSN: when DSN is empty the server
	// builds one from these fields. It is never persisted.
	Connection *ConnectionParams `json:"connection,omitempty" db:"-"`
	CreatedAt  time.Time         `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at" db:"updated_at"`
}

// PoolConfig controls the database connection pool behavior for a service.
type PoolConfig struct {
	MaxOpenConns    int           `yaml:"max_open_conns" json:"max_open_conns"`
	MaxIdleConns    int           `yaml:"max_idle_conns" json:"max_idle_conns"`
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime" json:"conn_max_lifetime"`
	ConnMaxIdleTime time.Duration `yaml:"conn_max_idle_time" json:"conn_max_idle_time"`
	PingInterval    time.Duration `yaml:"ping_interval" json:"ping_interval"`
}

// TimeoutConfig bounds database connection establishment and SQL operations.
// Durations are stored in SQLite as milliseconds and exposed by the admin API
// as integer seconds.
type TimeoutConfig struct {
	ConnectTimeout      time.Duration `json:"connect_timeout"`
	DefaultQueryTimeout time.Duration `json:"default_query_timeout"`
	MaxQueryTimeout     time.Duration `json:"max_query_timeout"`
}

const (
	RecommendedConnectTimeout      = 10 * time.Second
	RecommendedDefaultQueryTimeout = 30 * time.Second
	RecommendedMaxQueryTimeout     = 120 * time.Second
	MaxConnectTimeout              = 300 * time.Second
	MaxQueryTimeout                = time.Hour
	MaxPoolConnections             = 1000
	MaxPoolDuration                = 365 * 24 * time.Hour
)

// DefaultPoolConfig returns sensible defaults for a database connection pool.
func DefaultPoolConfig() PoolConfig {
	return PoolConfig{
		MaxOpenConns:    10,
		MaxIdleConns:    2,
		ConnMaxLifetime: 5 * time.Minute,
		ConnMaxIdleTime: 1 * time.Minute,
		PingInterval:    30 * time.Second,
	}
}

// SupportsConnectionTimeout reports drivers for which Faucet can configure a
// real connection-establishment timeout without rewriting the persisted DSN.
func SupportsConnectionTimeout(driver string) bool {
	switch driver {
	case "mssql", "postgres", "mysql":
		return true
	default:
		return false
	}
}

// DefaultTimeoutConfig returns recommended limits for a new data source. A
// zero connect timeout means this driver has no supported per-source setting.
func DefaultTimeoutConfig(driver string) TimeoutConfig {
	connectTimeout := time.Duration(0)
	if SupportsConnectionTimeout(driver) {
		connectTimeout = RecommendedConnectTimeout
	}
	return TimeoutConfig{
		ConnectTimeout:      connectTimeout,
		DefaultQueryTimeout: RecommendedDefaultQueryTimeout,
		MaxQueryTimeout:     RecommendedMaxQueryTimeout,
	}
}

// EffectiveQueryTimeout selects a default or requested per-operation budget,
// clamps caller requests to the configured maximum, and never extends an
// earlier parent-context deadline.
func EffectiveQueryTimeout(configured TimeoutConfig, requested time.Duration) time.Duration {
	def := configured.DefaultQueryTimeout
	if def <= 0 {
		def = RecommendedDefaultQueryTimeout
	}
	max := configured.MaxQueryTimeout
	if max < def {
		max = def
	}
	if max > MaxQueryTimeout {
		max = MaxQueryTimeout
	}
	effective := def
	if requested > 0 {
		effective = requested
	}
	if effective > max {
		effective = max
	}
	return effective
}

// ValidateResourceConfig rejects values that could disable or unreasonably
// widen resource limits. MaxIdleConns may be zero to disable idle retention;
// zero connection/query timeouts are not valid configured values.
func ValidateResourceConfig(driver string, pool PoolConfig, timeouts TimeoutConfig) error {
	if pool.MaxOpenConns < 1 || pool.MaxOpenConns > MaxPoolConnections {
		return fmt.Errorf("max_open_conns must be between 1 and %d", MaxPoolConnections)
	}
	if pool.MaxIdleConns < 0 || pool.MaxIdleConns > pool.MaxOpenConns {
		return errors.New("max_idle_conns must be between 0 and max_open_conns")
	}
	if pool.ConnMaxLifetime < 0 || pool.ConnMaxLifetime > MaxPoolDuration {
		return errors.New("conn_max_lifetime must be between 0 and 365 days")
	}
	if pool.ConnMaxIdleTime < 0 || pool.ConnMaxIdleTime > MaxPoolDuration {
		return errors.New("conn_max_idle_time must be between 0 and 365 days")
	}
	if SupportsConnectionTimeout(driver) {
		if timeouts.ConnectTimeout < time.Second || timeouts.ConnectTimeout > MaxConnectTimeout {
			return fmt.Errorf("connect_timeout must be between 1 and %d seconds", int(MaxConnectTimeout/time.Second))
		}
	} else if timeouts.ConnectTimeout != 0 {
		return fmt.Errorf("connect_timeout is not supported for driver %q", driver)
	}
	if timeouts.DefaultQueryTimeout < time.Second || timeouts.DefaultQueryTimeout > MaxQueryTimeout {
		return fmt.Errorf("default_query_timeout must be between 1 and %d seconds", int(MaxQueryTimeout/time.Second))
	}
	if timeouts.MaxQueryTimeout < timeouts.DefaultQueryTimeout || timeouts.MaxQueryTimeout > MaxQueryTimeout {
		return fmt.Errorf("max_query_timeout must be between default_query_timeout and %d seconds", int(MaxQueryTimeout/time.Second))
	}
	return nil
}

// ConnectionParams describes a database connection as individual fields
// rather than a driver-specific connection string. Which fields apply
// depends on the driver:
//
//	postgres, mysql, mssql, oracle: Host, Port, Database, Username, Password, SSLMode
//	sqlite:                         Path
//	snowflake:                      Account, Username, Password, Database, Schema, Warehouse, Role
//
// Options carries extra driver-specific query parameters verbatim.
type ConnectionParams struct {
	Host      string            `json:"host,omitempty"`
	Port      int               `json:"port,omitempty"`
	Database  string            `json:"database,omitempty"`
	Username  string            `json:"username,omitempty"`
	Password  string            `json:"password,omitempty"`
	SSLMode   string            `json:"ssl_mode,omitempty"`
	Path      string            `json:"path,omitempty"`
	Account   string            `json:"account,omitempty"`
	Schema    string            `json:"schema,omitempty"`
	Warehouse string            `json:"warehouse,omitempty"`
	Role      string            `json:"role,omitempty"`
	Options   map[string]string `json:"options,omitempty"`
}
