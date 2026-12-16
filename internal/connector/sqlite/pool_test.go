package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

func TestPoolLimitsAndConnectionRetirementApplyAtRuntime(t *testing.T) {
	c := New().(*SQLiteConnector)
	if err := c.Connect(connector.ConnectionConfig{Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 2, MaxIdleConns: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Disconnect() })

	db := c.DB()
	first, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c.ConfigurePool(model.PoolConfig{MaxOpenConns: 1, MaxIdleConns: 0})
	if got := db.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("max open connections = %d, want 1", got)
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := db.Conn(waitCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("pool wait error = %v, want deadline exceeded", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if got := db.Stats().Idle; got != 0 {
		t.Fatalf("idle connections = %d after MaxIdleConns=0, want 0", got)
	}
	c.ConfigurePool(model.PoolConfig{MaxOpenConns: 2, MaxIdleConns: 1})
	left, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	right, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := left.Close(); err != nil {
		t.Fatal(err)
	}
	if err := right.Close(); err != nil {
		t.Fatal(err)
	}
	if got := db.Stats().Idle; got > 1 {
		t.Fatalf("idle connections = %d after MaxIdleConns=1, want at most 1", got)
	}

	// The database/sql cleaner expires an idle connection based on the runtime
	// values. MaxLifetimeClosed and MaxIdleTimeClosed are observable evidence.
	c.ConfigurePool(model.PoolConfig{MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxLifetime: 30 * time.Millisecond})
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	conn, err = db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if db.Stats().MaxLifetimeClosed == 0 {
		t.Fatal("connection lifetime limit did not retire an idle connection")
	}

	c.ConfigurePool(model.PoolConfig{MaxOpenConns: 1, MaxIdleConns: 1, ConnMaxIdleTime: 30 * time.Millisecond})
	conn, err = db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	time.Sleep(1200 * time.Millisecond)
	conn, err = db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if db.Stats().MaxIdleTimeClosed == 0 {
		t.Fatal("connection idle-time limit did not retire an idle connection")
	}
}
