package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestWindowsYAMLTemplateLoadsWithOnlySupportedKeys(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller did not return the test source path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(sourceFile), "..", "..", ".."))
	templatePath := filepath.Join(repoRoot, "packaging", "windows", "faucet.yaml.example")
	content, err := os.ReadFile(templatePath)
	if err != nil {
		t.Fatal(err)
	}
	config := viper.New()
	config.SetConfigType("yaml")
	if err := config.ReadConfig(bytes.NewReader(content)); err != nil {
		t.Fatalf("ReadConfig(%s): %v", templatePath, err)
	}

	wantKeys := []string{"cors.allowed_origins", "mcp.allowed_hosts", "mcp.allowed_origins", "mcp.max_body_size", "server.host", "server.port", "server.trusted_proxies"}
	gotKeys := config.AllKeys()
	sort.Strings(gotKeys)
	if !reflect.DeepEqual(gotKeys, wantKeys) {
		t.Fatalf("template YAML keys = %v, want %v", gotKeys, wantKeys)
	}
	if got := config.GetString("server.host"); got != "127.0.0.1" {
		t.Fatalf("server.host = %q", got)
	}
	if got := config.GetInt("server.port"); got != 8080 {
		t.Fatalf("server.port = %d", got)
	}
	if got := config.GetInt64("mcp.max_body_size"); got != 1048576 {
		t.Fatalf("mcp.max_body_size = %d", got)
	}
	if got := config.Get("mcp.allowed_hosts"); !reflect.DeepEqual(got, []interface{}{}) {
		t.Fatalf("mcp.allowed_hosts raw value = %#v, want empty YAML sequence", got)
	}
	if got := config.Get("server.trusted_proxies"); !reflect.DeepEqual(got, []interface{}{}) {
		t.Fatalf("server.trusted_proxies raw value = %#v, want empty YAML sequence", got)
	}
}

func TestConfiguredTrustedProxies(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("FAUCET_SERVER_TRUSTED_PROXIES", "127.0.0.1 10.20.0.0/16")
	got, err := configuredTrustedProxies()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"127.0.0.1/32", "10.20.0.0/16"}
	if len(got) != len(want) {
		t.Fatalf("configuredTrustedProxies() = %v, want %v", got, want)
	}
	for i, prefix := range got {
		if prefix.String() != want[i] {
			t.Errorf("configuredTrustedProxies()[%d] = %q, want %q", i, prefix, want[i])
		}
	}

	t.Setenv("FAUCET_SERVER_TRUSTED_PROXIES", "proxy.example")
	if _, err := configuredTrustedProxies(); err == nil {
		t.Fatal("invalid trusted proxy configuration should fail")
	}
}

func TestMCPAllowedHostsEnvironmentUsesWhitespaceSeparatedValues(t *testing.T) {
	config := viper.New()
	config.SetEnvPrefix("FAUCET")
	config.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	config.AutomaticEnv()
	t.Setenv("FAUCET_MCP_ALLOWED_HOSTS", "faucet.example.com other.example.com:8443")
	got := config.GetStringSlice("mcp.allowed_hosts")
	want := []string{"faucet.example.com", "other.example.com:8443"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GetStringSlice(mcp.allowed_hosts) = %#v, want %#v", got, want)
	}
	if _, err := parseMCPAllowedHosts(got); err != nil {
		t.Fatalf("parsed valid environment values: %v", err)
	}
	if _, err := parseMCPAllowedHosts([]interface{}{"faucet.example.com", 8443}); err == nil {
		t.Fatal("non-string YAML sequence item should be rejected")
	}
	if _, err := parseMCPAllowedHosts("faucet.example.com"); err == nil {
		t.Fatal("YAML scalar should be rejected; the YAML type is a sequence")
	}
	if _, err := parseMCPAllowedHosts([]interface{}{"*.example.com"}); err == nil {
		t.Fatal("wildcard host should be rejected")
	}
}

func TestConfiguredMCPAllowedHostsReadsEnvironmentAndRejectsInvalidConfig(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	t.Setenv("FAUCET_MCP_ALLOWED_HOSTS", "faucet.example.com other.example.com")
	got, err := configuredMCPAllowedHosts()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"faucet.example.com", "other.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("configuredMCPAllowedHosts() = %#v, want %#v", got, want)
	}

	t.Setenv("FAUCET_MCP_ALLOWED_HOSTS", "*.example.com")
	if _, err := configuredMCPAllowedHosts(); err == nil {
		t.Fatal("invalid environment Host allowlist was accepted")
	}
	_ = os.Unsetenv("FAUCET_MCP_ALLOWED_HOSTS")
	viper.Set("mcp.allowed_hosts", 123)
	if _, err := configuredMCPAllowedHosts(); err == nil {
		t.Fatal("non-sequence YAML Host allowlist was accepted")
	}
}

func TestInitConfigSurfacesMalformedExplicitYAML(t *testing.T) {
	viper.Reset()
	t.Cleanup(viper.Reset)
	oldConfig := cfgFile
	configPath := filepath.Join(t.TempDir(), "faucet.yaml")
	if err := os.WriteFile(configPath, []byte("server:\n  host: one.example\n  host: two.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfgFile = configPath
	t.Cleanup(func() { cfgFile = oldConfig; configReadErr = nil })
	initConfig()
	if configReadErr == nil {
		t.Fatal("malformed explicit YAML was silently ignored")
	}
}

func TestViperConfigParseBehaviorForDuplicateAndUnknownKeys(t *testing.T) {
	duplicate := viper.New()
	duplicate.SetConfigType("yaml")
	if err := duplicate.ReadConfig(bytes.NewBufferString("server:\n  host: one.example\n  host: two.example\n")); err == nil {
		t.Fatal("duplicate YAML key was accepted")
	}

	unknown := viper.New()
	unknown.SetConfigType("yaml")
	if err := unknown.ReadConfig(bytes.NewBufferString("unsupported:\n  value: retained-but-unused\n")); err != nil {
		t.Fatalf("unknown key parsing behavior changed: %v", err)
	}
	if got := unknown.GetString("unsupported.value"); got != "retained-but-unused" {
		t.Fatalf("Viper did not retain the unknown YAML key: %q", got)
	}
}
