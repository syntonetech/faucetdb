package handler

import (
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestMCPInfoEndpointSchemeAndTrustedProxyMetadata(t *testing.T) {
	tests := []struct {
		name           string
		requestURL     string
		absoluteScheme string
		remoteAddr     string
		trusted        []netip.Prefix
		headers        map[string]string
		wantEndpoint   string
		setTLS         bool
	}{
		{
			name:       "direct HTTP ignores forwarding headers",
			requestURL: "http://internal:8080/api/v1/system/mcp", remoteAddr: "198.51.100.5:3210",
			headers:      map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "spoof.example", "Forwarded": "proto=https;host=spoof.example"},
			wantEndpoint: "http://internal:8080/mcp",
		},
		{
			name:       "direct HTTPS uses TLS scheme",
			requestURL: "https://faucet.example/api/v1/system/mcp", remoteAddr: "198.51.100.5:3210", setTLS: true,
			wantEndpoint: "https://faucet.example/mcp",
		},
		{
			name:           "absolute-form URL cannot claim HTTPS without TLS",
			requestURL:     "http://internal:8080/api/v1/system/mcp",
			absoluteScheme: "https",
			remoteAddr:     "198.51.100.5:3210",
			wantEndpoint:   "http://internal:8080/mcp",
		},
		{
			name:       "trusted proxy uses X-Forwarded metadata",
			requestURL: "http://127.0.0.1:8080/api/v1/system/mcp", remoteAddr: "10.0.2.15:3210",
			trusted:      []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")},
			headers:      map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "faucet.example"},
			wantEndpoint: "https://faucet.example/mcp",
		},
		{
			name:       "trusted proxy uses RFC Forwarded metadata",
			requestURL: "http://127.0.0.1:8080/api/v1/system/mcp", remoteAddr: "10.0.2.15:3210",
			trusted:      []netip.Prefix{netip.MustParsePrefix("10.0.2.15/32")},
			headers:      map[string]string{"Forwarded": `for=192.0.2.1;proto=https;host="faucet.example:8443"`},
			wantEndpoint: "https://faucet.example:8443/mcp",
		},
		{
			name:       "untrusted proxy cannot spoof HTTPS or host",
			requestURL: "http://internal:8080/api/v1/system/mcp", remoteAddr: "192.0.2.9:3210",
			trusted:      []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
			headers:      map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "spoof.example", "Forwarded": "proto=https;host=spoof.example"},
			wantEndpoint: "http://internal:8080/mcp",
		},
		{
			name:       "trusted proxy rejects multi-hop header values",
			requestURL: "http://127.0.0.1:8080/api/v1/system/mcp", remoteAddr: "10.0.2.15:3210",
			trusted:      []netip.Prefix{netip.MustParsePrefix("10.0.2.0/24")},
			headers:      map[string]string{"X-Forwarded-Proto": "https,http", "X-Forwarded-Host": "faucet.example,spoof.example"},
			wantEndpoint: "http://127.0.0.1:8080/mcp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t)
			req := httptest.NewRequest("GET", tt.requestURL, nil)
			req.RemoteAddr = tt.remoteAddr
			if tt.absoluteScheme != "" {
				req.URL.Scheme = tt.absoluteScheme
				req.TLS = nil
			}
			if tt.setTLS {
				req.TLS = &tls.ConnectionState{}
			}
			for key, value := range tt.headers {
				req.Header.Set(key, value)
			}
			env.handler.TrustedProxies = tt.trusted
			rr := httptest.NewRecorder()
			env.handler.MCPInfo(rr, req)
			assertStatus(t, rr, 200)

			var response struct {
				Endpoint string `json:"mcp_endpoint"`
			}
			if err := json.Unmarshal(rr.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Endpoint != tt.wantEndpoint {
				t.Fatalf("mcp_endpoint = %q, want %q", response.Endpoint, tt.wantEndpoint)
			}
		})
	}
}
