package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStreamableHTTPProtocolMethodsAndLegacyGETCancellation(t *testing.T) {
	srv := httptest.NewServer(NewMCPServer(nil, nil, nil).HTTPHandler(nil))
	defer srv.Close()
	client := &http.Client{Timeout: 3 * time.Second}

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		req, err := http.NewRequest(method, srv.URL+"/mcp", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("modern %s status = %d, want 405", method, resp.StatusCode)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Mcp-Protocol-Version", "2025-03-26")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		t.Fatalf("legacy GET status = %d, want 200", resp.StatusCode)
	}
	finished := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		close(finished)
	}()
	cancel()
	resp.Body.Close()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("legacy GET stream did not close after client cancellation")
	}
}
