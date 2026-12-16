package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

// PostgresConnector implements connector.Connector for PostgreSQL databases.
type PostgresConnector struct {
	db         *sqlx.DB
	schemaName string
}

// New creates a new PostgresConnector with default settings.
func New() connector.Connector {
	return &PostgresConnector{schemaName: "public"}
}

// Connect establishes a connection to the PostgreSQL database using the
// provided configuration. It configures connection pool settings and stores
// the schema name for introspection queries.
func (c *PostgresConnector) Connect(cfg connector.ConnectionConfig) error {
	pgxConfig, err := pgx.ParseConfig(cfg.DSN)
	if err != nil {
		return fmt.Errorf("postgres connect: %w", err)
	}
	if cfg.ConnectTimeout > 0 {
		// pgx applies ConnectTimeout across DNS, dial, TLS and startup/auth
		// negotiation for every fallback host, while preserving all DSN fields.
		pgxConfig.ConnectTimeout = cfg.ConnectTimeout
	}
	db := sqlx.NewDb(sql.OpenDB(stdlib.GetConnector(*pgxConfig)), "pgx")
	connector.ApplyPoolConfig(db, connector.PoolFromConnectionConfig(cfg))
	if err := connector.PingWithConnectTimeout(db, cfg.ConnectTimeout); err != nil {
		_ = db.Close()
		return fmt.Errorf("postgres connect: %w", err)
	}

	if cfg.SchemaName != "" {
		c.schemaName = cfg.SchemaName
	}

	c.db = db
	return nil
}

// ConfigurePool updates the existing PostgreSQL pool without replacing it.
func (c *PostgresConnector) ConfigurePool(pool model.PoolConfig) {
	if c.db != nil {
		connector.ApplyPoolConfig(c.db, pool)
	}
}

// BeginTx starts a new database transaction with the given options.
func (c *PostgresConnector) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, error) {
	return c.db.BeginTxx(ctx, opts)
}

// Disconnect closes the database connection pool.
func (c *PostgresConnector) Disconnect() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

// Ping verifies the database connection is alive.
func (c *PostgresConnector) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// DB returns the underlying sqlx.DB connection pool.
func (c *PostgresConnector) DB() *sqlx.DB {
	return c.db
}

// DiscoverDatabases lists connectable, non-template databases that the
// current PostgreSQL login has CONNECT privilege on.
func (c *PostgresConnector) DiscoverDatabases(ctx context.Context) ([]connector.DatabaseInfo, error) {
	rows, err := c.db.QueryxContext(ctx, `SELECT datname, datistemplate
		FROM pg_database
		WHERE datallowconn AND has_database_privilege(datname, 'CONNECT')
		ORDER BY datname
		LIMIT 500`)
	if err != nil {
		return nil, fmt.Errorf("query PostgreSQL database catalog: %w", err)
	}
	defer rows.Close()
	items := make([]connector.DatabaseInfo, 0)
	for rows.Next() {
		var item connector.DatabaseInfo
		if err := rows.Scan(&item.Name, &item.IsSystem); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// DriverName returns the driver identifier for PostgreSQL.
func (c *PostgresConnector) DriverName() string { return "postgres" }

// QuoteIdentifier wraps a SQL identifier in double quotes, escaping any
// embedded double quotes to prevent SQL injection.
func (c *PostgresConnector) QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// SupportsReturning indicates that PostgreSQL supports RETURNING clauses.
func (c *PostgresConnector) SupportsReturning() bool { return true }

// SupportsUpsert indicates that PostgreSQL supports ON CONFLICT (upsert).
func (c *PostgresConnector) SupportsUpsert() bool { return true }

// ParameterPlaceholder returns a PostgreSQL-style numbered parameter
// placeholder (e.g., $1, $2, $3).
func (c *PostgresConnector) ParameterPlaceholder(index int) string {
	return fmt.Sprintf("$%d", index)
}
