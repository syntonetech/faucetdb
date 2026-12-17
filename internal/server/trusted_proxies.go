package server

import (
	"fmt"
	"net/netip"
	"strings"
)

// ParseTrustedProxies parses the exact IPs and CIDRs that may supply external
// request metadata through Forwarded or X-Forwarded headers. An empty list
// trusts no forwarding headers.
func ParseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			return nil, fmt.Errorf("trusted proxy entry must not be empty")
		}
		if addr, err := netip.ParseAddr(entry); err == nil {
			if addr.Zone() != "" {
				return nil, fmt.Errorf("invalid trusted proxy %q: scoped IPv6 addresses are not supported", entry)
			}
			bits := 128
			if addr.Is4() {
				bits = 32
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits))
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: expected an IP address or CIDR", entry)
		}
		if prefix.Addr().Zone() != "" {
			return nil, fmt.Errorf("invalid trusted proxy %q: scoped IPv6 addresses are not supported", entry)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}
