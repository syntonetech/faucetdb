package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/connector/sqlite"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/go-chi/chi/v5"
)

func TestDatabaseOperationTimeoutReturnsUniformGatewayTimeout(t *testing.T) {
	registry := connector.NewRegistry()
	registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	config := connector.ConnectionConfig{
		Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
		Timeouts: model.TimeoutConfig{DefaultQueryTimeout: 25 * time.Millisecond, MaxQueryTimeout: time.Second},
	}
	if err := registry.Connect("db", config); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(registry.CloseAll)
	router := chi.NewRouter()
	router.Route("/{serviceName}", func(r chi.Router) {
		r.Use(databaseOperationTimeout(registry, nil))
		r.Get("/slow", func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("driver detail must not escape"))
		})
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/db/slow", nil))
	if recorder.Code != http.StatusGatewayTimeout {
		t.Fatalf("status=%d, body=%s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "Database operation timed out") || strings.Contains(recorder.Body.String(), "driver detail") {
		t.Fatalf("timeout response was not normalized: %s", recorder.Body.String())
	}
}

func TestDatabaseOperationTimeoutMarksStartedNDJSONStream(t *testing.T) {
	registry := connector.NewRegistry()
	registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	config := connector.ConnectionConfig{
		Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
		Timeouts: model.TimeoutConfig{DefaultQueryTimeout: 25 * time.Millisecond, MaxQueryTimeout: time.Second},
	}
	if err := registry.Connect("db", config); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(registry.CloseAll)
	router := chi.NewRouter()
	router.Route("/{serviceName}", func(r chi.Router) {
		r.Use(databaseOperationTimeout(registry, nil))
		r.Get("/stream", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
			<-r.Context().Done()
			_, _ = w.Write([]byte("partial row\n"))
		})
	})
	request := httptest.NewRequest(http.MethodGet, "/db/stream", nil)
	request.Header.Set("Accept", "application/x-ndjson")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	response := recorder.Result()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("stream status=%d, want the already-started stream status 200", response.StatusCode)
	}
	if got := response.Trailer.Get("X-Faucet-Query-Status"); got != "timed_out" {
		t.Fatalf("query status trailer=%q, want timed_out", got)
	}
}

func TestDatabaseOperationTimeoutPreservesEarlierRequestDeadline(t *testing.T) {
	registry := connector.NewRegistry()
	registry.RegisterDriver("sqlite", func() connector.Connector { return sqlite.New() })
	config := connector.ConnectionConfig{
		Driver: "sqlite", DSN: ":memory:", MaxOpenConns: 1, MaxIdleConns: 1,
		Timeouts: model.TimeoutConfig{DefaultQueryTimeout: 5 * time.Second, MaxQueryTimeout: 10 * time.Second},
	}
	if err := registry.Connect("db", config); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(registry.CloseAll)
	router := chi.NewRouter()
	router.Route("/{serviceName}", func(r chi.Router) {
		r.Use(databaseOperationTimeout(registry, nil))
		r.Get("/slow", func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			w.WriteHeader(http.StatusInternalServerError)
		})
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/db/slow", nil).WithContext(ctx)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusGatewayTimeout {
		t.Fatalf("request deadline was extended: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
