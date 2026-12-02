package handler

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

type discoveryTestConnector struct {
	connector.Connector
	config       connector.ConnectionConfig
	disconnected bool
	items        []connector.DatabaseInfo
}

func (c *discoveryTestConnector) Connect(cfg connector.ConnectionConfig) error {
	c.config = cfg
	return nil
}

func (c *discoveryTestConnector) Disconnect() error {
	c.disconnected = true
	return nil
}

func (c *discoveryTestConnector) DiscoverDatabases(context.Context) ([]connector.DatabaseInfo, error) {
	return c.items, nil
}

func TestDiscoverDatabasesUsesTemporaryMSSQLConnectionAndRedactsCredentials(t *testing.T) {
	env := newTestEnv(t)
	var temp *discoveryTestConnector
	env.registry.RegisterDriver("mssql", func() connector.Connector {
		temp = &discoveryTestConnector{items: []connector.DatabaseInfo{{Name: "Sales/北区", IsSystem: false}, {Name: "master", IsSystem: true}}}
		return temp
	})
	request := model.ServiceConfig{
		Driver: "mssql",
		Connection: &model.ConnectionParams{
			Host: "db.example.test", Port: 1433, Username: "reader", Password: "top-secret", SSLMode: "disable",
		},
	}
	response := env.do(t, "POST", "/api/v1/system/service/discover-databases", toJSON(t, request))
	assertStatus(t, response, 200)
	if temp == nil || !temp.disconnected {
		t.Fatal("temporary discovery connector was not closed")
	}
	parsed, err := url.Parse(temp.config.DSN)
	if err != nil {
		t.Fatalf("parse temporary DSN: %v", err)
	}
	if got := parsed.Query().Get("database"); got != "master" {
		t.Fatalf("initial database = %q, want master", got)
	}
	if got := parsed.Query().Get("connection timeout"); got != "5" {
		t.Fatalf("connection timeout = %q, want 5 seconds", got)
	}
	if len(env.registry.ListServices()) != 0 {
		t.Fatalf("discovery registered a persistent service: %v", env.registry.ListServices())
	}
	body := response.Body.String()
	if strings.Contains(body, "top-secret") || strings.Contains(body, "db.example.test") {
		t.Fatalf("discovery response leaked connection details: %s", body)
	}
	if !strings.Contains(body, "Sales/北区") || !strings.Contains(body, "master") {
		t.Fatalf("discovery response lost database names: %s", body)
	}
}

func TestDiscoveryErrorIsSanitized(t *testing.T) {
	err := errors.New("login failed for reader with password top-secret at sqlserver://reader:top-secret@db.internal")
	message := safeDiscoveryError("mssql", err)
	if strings.Contains(message, "top-secret") || strings.Contains(message, "db.internal") || strings.Contains(message, "sqlserver://") {
		t.Fatalf("discovery error exposed credentials or DSN: %q", message)
	}
}

func TestDiscoveryConnectTimeoutIsBounded(t *testing.T) {
	tests := []struct {
		driver     string
		dsn        string
		timeoutKey string
		tlsKey     string
		tlsValue   string
	}{
		{"postgres", "postgres://reader:secret@db.example.test:5432/postgres?connect_timeout=120&sslmode=verify-full", "connect_timeout", "sslmode", "verify-full"},
		{"mssql", "sqlserver://reader:secret@db.example.test:1433?database=master&Connection+Timeout=120&encrypt=true", "connection timeout", "encrypt", "true"},
	}
	for _, tc := range tests {
		t.Run(tc.driver, func(t *testing.T) {
			got, err := setDiscoveryConnectTimeout(tc.driver, tc.dsn)
			if err != nil {
				t.Fatal(err)
			}
			parsed, err := url.Parse(got)
			if err != nil {
				t.Fatal(err)
			}
			query := parsed.Query()
			if query.Get(tc.timeoutKey) != "5" || query.Get(tc.tlsKey) != tc.tlsValue {
				t.Fatalf("discovery DSN lost timeout bound or TLS policy: %s", got)
			}
			if tc.driver == "mssql" && query.Has("Connection Timeout") {
				t.Fatalf("case-variant unbounded timeout remains in discovery DSN: %s", got)
			}
		})
	}
}
