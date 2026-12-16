package mcp

import (
	"context"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/connector/sqlite"
	"github.com/faucetdb/faucet/internal/model"
)

func TestMCPRawSQLTimeoutDefaultsAndClampsClientRequest(t *testing.T) {
	tests := []struct {
		name           string
		defaultTimeout time.Duration
		maxTimeout     time.Duration
		requested      int
		want           time.Duration
	}{
		{"client request is capped by service maximum", 60 * time.Millisecond, 25 * time.Millisecond, 300, 25 * time.Millisecond},
		{"short client timeout wins", 60 * time.Second, 100 * time.Second, 1, time.Second},
		{"missing client timeout uses the service default", 20 * time.Millisecond, 80 * time.Millisecond, 0, 20 * time.Millisecond},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry := connector.NewRegistry()
			registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
			if err := registry.Connect("svc", connector.ConnectionConfig{
				Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
				Timeouts: model.TimeoutConfig{DefaultQueryTimeout: tc.defaultTimeout, MaxQueryTimeout: tc.maxTimeout},
			}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(registry.CloseAll)
			server := &MCPServer{registry: registry}
			var effective time.Duration
			wrapped := server.auditToolHandler("faucet_raw_sql", func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				audit := ctx.Value(auditContextKey{}).(*operationAudit)
				deadline, ok := ctx.Deadline()
				if !ok {
					t.Fatal("MCP tool context has no query deadline")
				}
				effective = time.Until(deadline)
				<-ctx.Done()
				if audit.EffectiveTimeoutMs == 0 {
					t.Fatal("timeout was not recorded for audit")
				}
				return &mcp.CallToolResult{}, nil
			})
			args := map[string]interface{}{"service": "svc"}
			if tc.requested != 0 {
				args["timeout"] = tc.requested
			}
			started := time.Now()
			result, err := wrapped(context.Background(), mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "faucet_raw_sql", Arguments: args}})
			if err != nil {
				t.Fatal(err)
			}
			if result == nil || !result.IsError || len(result.Content) == 0 {
				t.Fatalf("timeout did not produce an MCP error: %+v", result)
			}
			text := result.Content[0].(mcp.TextContent).Text
			if text != "Database operation timed out." {
				t.Fatalf("timeout response=%q", text)
			}
			if elapsed := time.Since(started); elapsed > tc.want+150*time.Millisecond {
				t.Fatalf("query exceeded its budget: elapsed=%v budget=%v", elapsed, tc.want)
			}
			if effective > tc.want+50*time.Millisecond || effective < tc.want-50*time.Millisecond {
				t.Fatalf("effective deadline=%v, want about %v", effective, tc.want)
			}
		})
	}
}

func TestMCPQueryTimeoutDoesNotExtendEarlierRequestDeadline(t *testing.T) {
	registry := connector.NewRegistry()
	registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	if err := registry.Connect("svc", connector.ConnectionConfig{
		Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
		Timeouts: model.TimeoutConfig{DefaultQueryTimeout: 5 * time.Second, MaxQueryTimeout: 10 * time.Second},
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(registry.CloseAll)
	server := &MCPServer{registry: registry}
	wrapped := server.auditToolHandler("faucet_query", func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		<-ctx.Done()
		return &mcp.CallToolResult{}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, err := wrapped(ctx, mcp.CallToolRequest{Params: mcp.CallToolParams{Name: "faucet_query", Arguments: map[string]interface{}{"service": "svc"}}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError || result.Content[0].(mcp.TextContent).Text != "Database operation timed out." {
		t.Fatalf("parent deadline was not preserved: %+v", result)
	}
	if time.Since(started) > 250*time.Millisecond {
		t.Fatalf("request deadline was extended: %v", time.Since(started))
	}
}
