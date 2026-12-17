package server

import "testing"

func TestParseTrustedProxies(t *testing.T) {
	prefixes, err := ParseTrustedProxies([]string{"127.0.0.1", "10.20.0.0/16", "2001:db8::1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(prefixes) != 3 || prefixes[0].String() != "127.0.0.1/32" || prefixes[1].String() != "10.20.0.0/16" || prefixes[2].String() != "2001:db8::1/128" {
		t.Fatalf("ParseTrustedProxies() = %v", prefixes)
	}
	if got, err := ParseTrustedProxies(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty trusted proxy list = %v, %v; want no trusted proxies", got, err)
	}
	for _, invalid := range []string{"", "proxy.example", "10.0.0.1/99", "http://127.0.0.1"} {
		if _, err := ParseTrustedProxies([]string{invalid}); err == nil {
			t.Errorf("ParseTrustedProxies(%q) should fail", invalid)
		}
	}
}
