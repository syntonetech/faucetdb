package middleware

import (
	"net/http"
	"net/url"
	"strings"
)

// RequireAllowedOrigin rejects browser-originated MCP requests unless the
// exact origin is listed. Non-browser MCP clients commonly omit Origin and
// remain supported. An empty allowlist denies every request that supplies it.
func RequireAllowedOrigin(allowed []string) func(http.Handler) http.Handler {
	allow := make(map[string]struct{}, len(allowed))
	for _, origin := range allowed {
		origin = strings.TrimSpace(origin)
		parsed, err := url.Parse(origin)
		if err == nil && parsed.Scheme != "" && parsed.Host != "" && parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == "" && parsed.User == nil {
			allow[parsed.Scheme+"://"+parsed.Host] = struct{}{}
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origins := r.Header.Values("Origin")
			if len(origins) > 1 {
				http.Error(w, "origin not allowed", http.StatusForbidden)
				return
			}
			if len(origins) == 1 {
				parsed, err := url.Parse(origins[0])
				if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
					http.Error(w, "origin not allowed", http.StatusForbidden)
					return
				}
				if _, ok := allow[parsed.Scheme+"://"+parsed.Host]; !ok {
					http.Error(w, "origin not allowed", http.StatusForbidden)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
