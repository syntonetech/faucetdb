package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"io"
	"sync"
	"testing"

	"github.com/jmoiron/sqlx"
)

type routineNullDriver struct{}
type routineNullConn struct{}
type routineNullRows struct{ sent bool }

var registerRoutineNull sync.Once

func (routineNullDriver) Open(string) (driver.Conn, error)  { return routineNullConn{}, nil }
func (routineNullConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (routineNullConn) Close() error                        { return nil }
func (routineNullConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }
func (routineNullConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &routineNullRows{}, nil
}
func (*routineNullRows) Columns() []string {
	return []string{"routine_name", "routine_type", "data_type"}
}
func (*routineNullRows) Close() error { return nil }
func (r *routineNullRows) Next(dest []driver.Value) error {
	if r.sent {
		return io.EOF
	}
	r.sent = true
	dest[0] = "procedure_without_return"
	dest[1] = "PROCEDURE"
	dest[2] = nil
	return nil
}

func TestFetchRoutinesPreservesNullReturnType(t *testing.T) {
	registerRoutineNull.Do(func() { sql.Register("faucet-routine-null-test", routineNullDriver{}) })
	db, err := sqlx.Open("faucet-routine-null-test", "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	conn := &PostgresConnector{db: db, schemaName: "public"}
	routines, err := conn.fetchRoutines(context.Background())
	if err != nil {
		t.Fatalf("NULL routine return type should scan successfully: %v", err)
	}
	if len(routines) != 1 || routines[0].DataType != nil {
		t.Fatalf("NULL was not preserved: %#v", routines)
	}
}

func TestPostgresExactTransportTypes(t *testing.T) {
	if goType, jsonType := mapPostgresType("numeric", "numeric"); goType != "string" || jsonType != "string(decimal)" {
		t.Fatalf("numeric mapped to %s/%s", goType, jsonType)
	}
	if goType, jsonType := mapPostgresType("int8", "bigint"); goType != "int64" || jsonType != "string(bigint)" {
		t.Fatalf("bigint mapped to %s/%s", goType, jsonType)
	}
	if _, jsonType := mapPostgresType("timestamp", "timestamp without time zone"); jsonType != "string(datetime-local)" {
		t.Fatalf("timestamp mapped to %s", jsonType)
	}
	if _, jsonType := mapPostgresType("timestamptz", "timestamp with time zone"); jsonType != "string(date-time)" {
		t.Fatalf("timestamptz mapped to %s", jsonType)
	}
}

func TestPostgresEmptyIndexesSerializeAsArray(t *testing.T) {
	indexes := normalizeIndexes(nil)
	if indexes == nil {
		t.Fatal("completed index scan must return an empty slice, not nil")
	}
	encoded, err := json.Marshal(indexes)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != "[]" {
		t.Fatalf("empty indexes serialized as %s, want []", encoded)
	}
}
