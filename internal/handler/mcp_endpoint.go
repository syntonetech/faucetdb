package handler

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

func mcpEndpointForRequest(r *http.Request, trustedProxies []netip.Prefix) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.URL.Scheme, "https") {
		scheme = "https"
	}
	host := r.Host
	if host == "" && r.URL != nil {
		host = r.URL.Host
	}

	if !remoteAddressTrusted(r.RemoteAddr, trustedProxies) {
		return scheme + "://" + host + "/mcp"
	}

	if values := r.Header.Values("Forwarded"); len(values) > 0 {
		if len(values) == 1 {
			proto, forwardedHost, ok := parseForwarded(values[0])
			if ok {
				if proto != "" {
					scheme = proto
				}
				if forwardedHost != "" {
					host = forwardedHost
				}
			}
		}
		// A present but malformed or multi-hop Forwarded value is treated as
		// untrusted; do not mix it with the legacy X-Forwarded headers.
		return scheme + "://" + host + "/mcp"
	}

	if values := r.Header.Values("X-Forwarded-Proto"); len(values) == 1 {
		if proto := strings.ToLower(strings.TrimSpace(values[0])); proto == "http" || proto == "https" {
			scheme = proto
		}
	}
	if values := r.Header.Values("X-Forwarded-Host"); len(values) == 1 {
		if forwardedHost := strings.TrimSpace(values[0]); validForwardedHost(forwardedHost) {
			host = forwardedHost
		}
	}
	return scheme + "://" + host + "/mcp"
}

func remoteAddressTrusted(remoteAddr string, trustedProxies []netip.Prefix) bool {
	if len(trustedProxies) == 0 || remoteAddr == "" {
		return false
	}
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	for _, prefix := range trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func parseForwarded(header string) (proto, host string, ok bool) {
	if strings.ContainsAny(header, ",\r\n") {
		return "", "", false
	}
	for _, field := range strings.Split(header, ";") {
		key, value, found := strings.Cut(strings.TrimSpace(field), "=")
		if !found || key == "" || value == "" {
			return "", "", false
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "\"") {
			unquoted, err := strconv.Unquote(value)
			if err != nil {
				return "", "", false
			}
			value = unquoted
		} else if strings.ContainsAny(value, " \t\"\\") {
			return "", "", false
		}
		switch key {
		case "proto":
			if proto != "" {
				return "", "", false
			}
			proto = strings.ToLower(value)
			if proto != "http" && proto != "https" {
				return "", "", false
			}
		case "host":
			if host != "" || !validForwardedHost(value) {
				return "", "", false
			}
			host = value
		}
	}
	return proto, host, true
}

func validForwardedHost(host string) bool {
	if host == "" || strings.TrimSpace(host) != host || strings.ContainsAny(host, "/\\?#@,\r\n\t ") {
		return false
	}
	parsed, err := url.Parse("http://" + host)
	return err == nil && parsed.Host == host && parsed.User == nil && parsed.Path == "" && parsed.RawQuery == "" && parsed.Fragment == ""
}
