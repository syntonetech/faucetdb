package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The admin UI and the MCP endpoint share /mcp. Browsers must get the page;
// MCP clients must reach the MCP handler (which requires auth).
func TestMCPPathSharedWithUI(t *testing.T) {
	env := newTestEnv(t)

	get := func(accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		rr := httptest.NewRecorder()
		env.server.Router().ServeHTTP(rr, req)
		return rr
	}

	browser := get("text/html,application/xhtml+xml,*/*;q=0.8")
	if ct := browser.Header().Get("Content-Type"); browser.Code == http.StatusOK && !strings.HasPrefix(ct, "text/html") {
		t.Errorf("browser navigation: got %d %q, want the UI page", browser.Code, ct)
	}

	for _, accept := range []string{"text/event-stream", "application/json, text/event-stream", ""} {
		rr := get(accept)
		if strings.HasPrefix(rr.Header().Get("Content-Type"), "text/html") {
			t.Errorf("Accept %q: got the UI page, want the MCP handler", accept)
		}
		if rr.Code != http.StatusUnauthorized {
			t.Errorf("Accept %q: status %d, want 401 from MCP auth", accept, rr.Code)
		}
	}
}

func TestSPAHistoryFallback(t *testing.T) {
	env := newTestEnv(t)
	getHTML := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
		rr := httptest.NewRecorder()
		env.server.Router().ServeHTTP(rr, req)
		return rr
	}

	for _, target := range []string{
		"/",
		"/business-knowledge",
		"/business-knowledge?view=edit",
		"/services",
		"/schema",
		"/api-explorer",
		"/roles",
		"/api-keys",
		"/settings",
		"/mcp-config",
		"/setup",
		"/admin",
		"/a-future-frontend-route",
	} {
		t.Run(target, func(t *testing.T) {
			rr := getHTML(target)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s returned %d, want 200: %s", target, rr.Code, rr.Body.String())
			}
			if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Fatalf("GET %s content type = %q, want HTML", target, ct)
			}
			if !strings.Contains(rr.Body.String(), `<div id="app">`) {
				t.Fatalf("GET %s did not serve the SPA entry point", target)
			}
		})
	}

	icon := getHTML("/favicon.svg")
	if icon.Code != http.StatusOK || !strings.HasPrefix(icon.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatalf("favicon response = %d %q, want an SVG static file", icon.Code, icon.Header().Get("Content-Type"))
	}

	for _, target := range []string{
		"/assets/missing-history-fallback-test.js",
		"/assets/missing-history-fallback-test.css",
		"/admin/missing-history-fallback-test.js",
	} {
		t.Run(target, func(t *testing.T) {
			rr := getHTML(target)
			if rr.Code != http.StatusNotFound {
				t.Fatalf("GET %s returned %d, want 404", target, rr.Code)
			}
			if strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("GET %s unexpectedly returned the SPA: %s", target, rr.Body.String())
			}
		})
	}

	for _, target := range []string{"/api/v1/not-a-route", "/mcp", "/healthz", "/readyz"} {
		t.Run(target, func(t *testing.T) {
			rr := getHTML(target)
			if strings.Contains(rr.Header().Get("Content-Type"), "text/html") || strings.Contains(rr.Body.String(), `<div id="app">`) {
				t.Fatalf("GET %s was intercepted by the SPA fallback", target)
			}
		})
	}

	setupReq := httptest.NewRequest(http.MethodGet, "/api/v1/setup", nil)
	setupReq.Header.Set("Accept", "text/html")
	setupResponse := httptest.NewRecorder()
	env.server.Router().ServeHTTP(setupResponse, setupReq)
	if setupResponse.Code != http.StatusOK || strings.Contains(setupResponse.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("setup API response = %d %q, want its JSON response", setupResponse.Code, setupResponse.Header().Get("Content-Type"))
	}

	// A service REST path remains an API response even when a browser asks for HTML.
	rr := getHTML("/api/v1/sales_ro/_table")
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("service REST status = %d, want auth response 401", rr.Code)
	}
	if strings.Contains(rr.Header().Get("Content-Type"), "text/html") || strings.Contains(rr.Body.String(), `<div id="app">`) {
		t.Fatalf("service REST path was intercepted by the SPA fallback: %s", rr.Body.String())
	}
}
