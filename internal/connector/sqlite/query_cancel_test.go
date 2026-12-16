package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
)

func TestQueryContextCancellationReleasesConnection(t *testing.T) {
	c := New().(*SQLiteConnector)
	if err := c.Connect(connector.ConnectionConfig{Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	rows, err := c.DB().QueryxContext(ctx, `WITH RECURSIVE cnt(x) AS (VALUES(0) UNION ALL SELECT x+1 FROM cnt WHERE x<100000000) SELECT sum(x) FROM cnt`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
		}
		err = rows.Err()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled query error=%v, want context deadline exceeded", err)
	}

	var one int
	if err := c.DB().GetContext(context.Background(), &one, "SELECT 1"); err != nil || one != 1 {
		t.Fatalf("pool unusable after cancellation: value=%d err=%v", one, err)
	}
}

func TestTransactionContextCancellationRollsBack(t *testing.T) {
	c := New().(*SQLiteConnector)
	if err := c.Connect(connector.ConnectionConfig{Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })
	if _, err := c.DB().ExecContext(context.Background(), "CREATE TABLE tx_cancel (id INTEGER PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	tx, err := c.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO tx_cancel(id) VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	cancel()
	// database/sql rolls back transactions whose BeginTx context is canceled.
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("rollback after context cancellation: %v", err)
	}
	var count int
	if err := c.DB().GetContext(context.Background(), &count, "SELECT COUNT(*) FROM tx_cancel"); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("row count after cancellation rollback = %d, want 0", count)
	}
}
