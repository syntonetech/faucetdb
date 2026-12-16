package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/sijms/go-ora/v2"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

// OracleConnector implements connector.Connector for Oracle databases.
type OracleConnector struct {
	db         *sqlx.DB
	schemaName string
}

// New creates a new OracleConnector with default settings.
func New() connector.Connector {
	return &OracleConnector{}
}

// Connect establishes a connection to the Oracle database using the provided
// configuration. It configures connection pool settings and stores the schema
// name for introspection queries.
func (c *OracleConnector) Connect(cfg connector.ConnectionConfig) error {
	db, err := sqlx.Open("oracle", cfg.DSN)
	if err != nil {
		return fmt.Errorf("oracle connect: %w", err)
	}
	connector.ApplyPoolConfig(db, connector.PoolFromConnectionConfig(cfg))
	if err := connector.PingWithConnectTimeout(db, cfg.ConnectTimeout); err != nil {
		_ = db.Close()
		return fmt.Errorf("oracle connect: %w", err)
	}

	if cfg.SchemaName != "" {
		c.schemaName = strings.ToUpper(cfg.SchemaName)
	}

	// If no schema name provided, query the current user (Oracle's default schema)
	if c.schemaName == "" {
		var user string
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := db.GetContext(ctx, &user, "SELECT USER FROM DUAL"); err == nil && user != "" {
			c.schemaName = strings.ToUpper(user)
		}
	}

	c.db = db
	return nil
}

// ConfigurePool updates the existing Oracle pool without replacing it.
func (c *OracleConnector) ConfigurePool(pool model.PoolConfig) {
	if c.db != nil {
		connector.ApplyPoolConfig(c.db, pool)
	}
}

// BeginTx starts a new database transaction with the given options.
func (c *OracleConnector) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, error) {
	return c.db.BeginTxx(ctx, opts)
}

// Disconnect closes the database connection pool.
func (c *OracleConnector) Disconnect() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

// Ping verifies the database connection is alive.
func (c *OracleConnector) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// DB returns the underlying sqlx.DB connection pool.
func (c *OracleConnector) DB() *sqlx.DB {
	return c.db
}

// DriverName returns the driver identifier for Oracle.
func (c *OracleConnector) DriverName() string { return "oracle" }

// QuoteIdentifier wraps a SQL identifier in double quotes, escaping any
// embedded double quotes to prevent SQL injection.
func (c *OracleConnector) QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// SupportsReturning indicates that Oracle does NOT support PostgreSQL-style
// RETURNING clauses. Oracle has RETURNING INTO which requires bound OUT
// variables, incompatible with the standard query-rows pattern.
func (c *OracleConnector) SupportsReturning() bool { return false }

// SupportsUpsert indicates that Oracle does NOT support simple upsert syntax.
// Oracle uses MERGE statements which have a substantially different structure.
func (c *OracleConnector) SupportsUpsert() bool { return false }

// ParameterPlaceholder returns an Oracle-style numbered parameter
// placeholder (e.g., :1, :2, :3).
func (c *OracleConnector) ParameterPlaceholder(index int) string {
	return fmt.Sprintf(":%d", index)
}
