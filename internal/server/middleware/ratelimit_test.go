package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitIgnoresUntrustedForwardedHeaders(t *testing.T) {
	h := RateLimit(1)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	request := func(remoteAddr, forwardedFor string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = remoteAddr
		r.Header.Set("X-Forwarded-For", forwardedFor)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if got := request("192.0.2.10:1234", "203.0.113.1").Code; got != http.StatusNoContent {
		t.Fatalf("first request status = %d, want %d", got, http.StatusNoContent)
	}
	if got := request("192.0.2.10:5678", "203.0.113.2").Code; got != http.StatusTooManyRequests {
		t.Fatalf("same RemoteAddr with a spoofed X-Forwarded-For status = %d, want %d", got, http.StatusTooManyRequests)
	}
	if got := request("192.0.2.11:1234", "203.0.113.1").Code; got != http.StatusNoContent {
		t.Fatalf("different RemoteAddr status = %d, want %d", got, http.StatusNoContent)
	}
}
