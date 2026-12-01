package mcp

import (
	"strings"
	"testing"
)

func TestSanitizeMCPErrorRedactsCredentialsTokensAndWindowsPaths(t *testing.T) {
	input := `dial failed password=secret123 url=postgres://api:db-secret@db.example/app token=eyJabcdefgh.abcdefgh.abcdefgh faucet_0123456789 C:\\Faucet\\Config\\db.sqlite: syntax error near SELECT`
	got := sanitizeMCPError(input)
	for _, secret := range []string{"secret123", "db-secret", "eyJabcdefgh", "faucet_0123456789", `C:\\Faucet\\Config`} {
		if strings.Contains(got, secret) {
			t.Errorf("sanitized error still contains %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "syntax error near SELECT") {
		t.Errorf("ordinary SQL diagnostics were removed: %s", got)
	}
}
