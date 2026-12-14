package mssql

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
)

// Read-only staging check. Use an existing fixture; never provision objects
// or change metadata visibility as part of an introspection test.
func TestPrimaryKeyAgainstKeyConstraints(t *testing.T) {
	dsn := os.Getenv("FAUCET63_MSSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("no staging connection")
	}
	schema, name := os.Getenv("FAUCET63_MSSQL_TEST_SCHEMA"), os.Getenv("FAUCET63_MSSQL_TEST_TABLE")
	if schema == "" || name == "" {
		t.Fatal("explicit staging schema and table required")
	}
	c := &MSSQLConnector{}
	if err := c.Connect(connector.ConnectionConfig{DSN: dsn, SchemaName: schema}); err != nil {
		t.Fatal("staging connection failed")
	}
	defer c.Disconnect()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	got, err := c.IntrospectTable(ctx, name)
	if err != nil {
		t.Fatal("introspection failed")
	}
	const independent = `SELECT COL_NAME(k.parent_object_id, ic.column_id)
 FROM sys.key_constraints k JOIN sys.objects t ON k.parent_object_id=t.object_id
 JOIN sys.schemas s ON s.schema_id=t.schema_id
 JOIN sys.index_columns ic ON ic.object_id=k.parent_object_id AND ic.index_id=k.unique_index_id
 WHERE s.name=@p1 AND t.name=@p2 AND k.type='PK' AND ic.key_ordinal>0
 ORDER BY ic.key_ordinal`
	var want []string
	if err = c.db.SelectContext(ctx, &want, independent, schema, name); err != nil {
		t.Fatal("independent lookup failed")
	}
	if got.Schema != schema || got.Name != name || !slices.Equal(got.PrimaryKey, want) {
		t.Fatal("identity or ordered key mismatch")
	}
	for _, col := range got.Columns {
		if col.IsPrimaryKey != slices.Contains(want, col.Name) {
			t.Fatal("column flag mismatch")
		}
	}
}
