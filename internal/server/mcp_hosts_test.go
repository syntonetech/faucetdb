package server

import "testing"

func TestValidateMCPAllowedHosts(t *testing.T) {
	tests := []struct {
		name  string
		hosts []string
		want  bool
	}{
		{name: "empty default", hosts: nil, want: true},
		{name: "exact DNS host", hosts: []string{"faucet.di.syntone.cc"}, want: true},
		{name: "DNS host and port", hosts: []string{"Faucet.DI.Syntone.CC:443"}, want: true},
		{name: "IPv4", hosts: []string{"127.0.0.1"}, want: true},
		{name: "IPv6", hosts: []string{"[2001:db8::1]", "2001:db8::2", "[2001:db8::3]:8443"}, want: true},
		{name: "wildcard", hosts: []string{"*"}},
		{name: "wildcard suffix", hosts: []string{"*.example.com"}},
		{name: "scheme", hosts: []string{"https://faucet.di.syntone.cc"}},
		{name: "path", hosts: []string{"faucet.di.syntone.cc/mcp"}},
		{name: "empty item", hosts: []string{""}},
		{name: "surrounding whitespace", hosts: []string{" faucet.di.syntone.cc "}},
		{name: "invalid DNS label", hosts: []string{"-bad.example.com"}},
		{name: "invalid port", hosts: []string{"faucet.di.syntone.cc:abc"}},
		{name: "missing port", hosts: []string{"faucet.di.syntone.cc:"}},
		{name: "port out of range", hosts: []string{"faucet.di.syntone.cc:65536"}},
		{name: "bracketed DNS name", hosts: []string{"[faucet.di.syntone.cc]"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateMCPAllowedHosts(tt.hosts)
			if (err == nil) != tt.want {
				t.Fatalf("ValidateMCPAllowedHosts(%q) error = %v, want success=%v", tt.hosts, err, tt.want)
			}
		})
	}
}
