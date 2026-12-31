package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"

	"github.com/jmoiron/sqlx"
	mssqlDriver "github.com/microsoft/go-mssqldb"
	"github.com/microsoft/go-mssqldb/msdsn"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

// MSSQLConnector implements connector.Connector for SQL Server databases.
type MSSQLConnector struct {
	db                *sqlx.DB
	schemaName        string
	metadataMu        sync.Mutex
	metadataLoaded    bool
	fieldDescriptions map[string]map[string]string
}

// New creates a new MSSQLConnector with default settings.
func New() connector.Connector {
	return &MSSQLConnector{schemaName: "dbo"}
}

// Connect establishes a connection to the SQL Server database using the
// provided configuration. It configures connection pool settings and stores
// the schema name for introspection queries.
func (c *MSSQLConnector) Connect(cfg connector.ConnectionConfig) error {
	dsnConfig, err := msdsn.Parse(cfg.DSN)
	if err != nil {
		return fmt.Errorf("mssql connect: %w", err)
	}
	if cfg.ConnectTimeout > 0 {
		// The Faucet setting is authoritative for both TCP dialing and the SQL
		// Server login exchange. Parsing and rebuilding through msdsn preserves
		// URL, ADO, ODBC, TLS and other existing options without duplicate keys.
		dsnConfig.ConnTimeout = cfg.ConnectTimeout
		dsnConfig.DialTimeout = cfg.ConnectTimeout
	}
	db := sqlx.NewDb(sql.OpenDB(mssqlDriver.NewConnectorConfig(dsnConfig)), "sqlserver")
	connector.ApplyPoolConfig(db, connector.PoolFromConnectionConfig(cfg))
	if err := connector.PingWithConnectTimeout(db, cfg.ConnectTimeout); err != nil {
		_ = db.Close()
		return fmt.Errorf("mssql connect: %w", err)
	}

	if cfg.SchemaName != "" {
		c.schemaName = cfg.SchemaName
	}

	c.metadataMu.Lock()
	c.db = db
	c.metadataLoaded = false
	c.fieldDescriptions = nil
	c.metadataMu.Unlock()
	return nil
}

// ConfigurePool updates the existing SQL Server pool without replacing it.
func (c *MSSQLConnector) ConfigurePool(pool model.PoolConfig) {
	if c.db != nil {
		connector.ApplyPoolConfig(c.db, pool)
	}
}

// BeginTx starts a new database transaction with the given options.
func (c *MSSQLConnector) BeginTx(ctx context.Context, opts *sql.TxOptions) (*sqlx.Tx, error) {
	return c.db.BeginTxx(ctx, opts)
}

// Disconnect closes the database connection pool.
func (c *MSSQLConnector) Disconnect() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

// Ping verifies the database connection is alive.
func (c *MSSQLConnector) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// DB returns the underlying sqlx.DB connection pool.
func (c *MSSQLConnector) DB() *sqlx.DB {
	return c.db
}

// DiscoverDatabases lists online databases for which the login has access.
// SQL Server returns the system-catalog result directly; no sysadmin role is
// required and database names are not interpolated into SQL.
func (c *MSSQLConnector) DiscoverDatabases(ctx context.Context) ([]connector.DatabaseInfo, error) {
	rows, err := c.db.QueryxContext(ctx, `SELECT TOP (500) name, CASE WHEN database_id <= 4 THEN 1 ELSE 0 END AS is_system
		FROM sys.databases
		WHERE state = 0 AND HAS_DBACCESS(name) = 1
		ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("query SQL Server database catalog: %w", err)
	}
	defer rows.Close()
	items := make([]connector.DatabaseInfo, 0)
	for rows.Next() {
		var item connector.DatabaseInfo
		var system int
		if err := rows.Scan(&item.Name, &system); err != nil {
			return nil, err
		}
		item.IsSystem = system != 0
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// DriverName returns the driver identifier for SQL Server.
func (c *MSSQLConnector) DriverName() string { return "mssql" }

// QuoteIdentifier wraps a SQL identifier in brackets, escaping any
// embedded closing brackets to prevent SQL injection.
func (c *MSSQLConnector) QuoteIdentifier(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

// SupportsReturning indicates that SQL Server does NOT support the RETURNING
// clause. Use OUTPUT INSERTED.* instead.
func (c *MSSQLConnector) SupportsReturning() bool { return false }

// SupportsUpsert indicates that SQL Server supports upsert via MERGE.
func (c *MSSQLConnector) SupportsUpsert() bool { return true }

// ParameterPlaceholder returns a SQL Server-style numbered parameter
// placeholder (e.g., @p1, @p2, @p3).
func (c *MSSQLConnector) ParameterPlaceholder(index int) string {
	return fmt.Sprintf("@p%d", index)
}
