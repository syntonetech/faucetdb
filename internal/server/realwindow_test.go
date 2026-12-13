package server

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/model"
)

func TestRealHeartbeatWindow(t *testing.T) {
	if os.Getenv("FAUCET_LONG_SSE_TEST") != "1" {
		t.Skip("set FAUCET_LONG_SSE_TEST=1 for 90s heartbeat regression")
	}
	env := newTestEnv(t)
	key := createRoleWithKey(t, env, "stream", "faucet_stream_test_00000000000001", []model.RoleAccess{{ServiceName: "*", Component: "*", VerbMask: model.VerbGet}})
	srv := httptest.NewUnstartedServer(env.server)
	srv.Config.WriteTimeout = 60 * time.Second
	srv.Start()
	defer srv.Close()
	client := &http.Client{Timeout: 100 * time.Second}
	req, _ := http.NewRequest("GET", srv.URL+"/mcp", nil)
	req.Header.Set("X-API-Key", key)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	start := time.Now()
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	t.Log("headers", res.StatusCode, time.Since(start))
	sc := bufio.NewScanner(res.Body)
	count := 0
	for sc.Scan() {
		if strings.Contains(sc.Text(), "ping") {
			count++
			t.Log("ping", count, time.Since(start))
			if count == 3 {
				env.server.stopStreams()
			}
		}
	}
	if count != 3 || sc.Err() != nil {
		t.Fatalf("count %d err %v", count, sc.Err())
	}
}
