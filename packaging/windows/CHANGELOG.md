# v0.1.15-syntone.4

- Expose the mcp-go v1.7.0 exact Host allowlist as `mcp.allowed_hosts` and `FAUCET_MCP_ALLOWED_HOSTS` for reverse-proxy deployments. The SDK loopback/DNS-rebinding protection remains enabled; empty configuration retains its original default behavior.
- Validate YAML sequence element types, reject malformed authorities and wildcard Host entries at startup.
- Replace the Windows example config with a Chinese-documented template containing only keys the current YAML/Viper code reads. Keep the generated JWT secret and SQLite-managed business configuration outside the template.
- Add proxy Host/Origin independence, SDK port/case matching, invalid configuration, and release-template loading regression tests.
- Add PowerShell 5.1 IIS/Nginx deployment, backup and rollback instructions. Preserve Start.bat's `stdin=NUL` and HttpPlatformHandler dynamic port.

## Configuration change from .3 to .4

**New:** `mcp.allowed_hosts` (YAML string sequence) and `FAUCET_MCP_ALLOWED_HOSTS` (whitespace-separated environment string). Add only the public Host actually forwarded by the trusted proxy, for example `faucet.di.syntone.cc`. YAML should use a list. A host without a port matches any port per mcp-go; a host with a port is restricted to that authority (with SDK's default 80/443 matching behavior).

**Unchanged:** `mcp.allowed_origins`, `mcp.max_body_size`, `cors.allowed_origins`, `server.host`, `server.port`, JWT secret persistence, and all SQLite-backed business configuration. Host and Origin remain separate checks. No existing config is overwritten or migrated automatically.

**Not carried forward from the old `faucet config init` text:** sample entries such as `mcp.enabled`, `mcp.transport`, `server.enable_ui`, nested `server.cors`, `server.read_timeout`, `server.write_timeout`, top-level `services`, `config_db`, `auth.api_key_header`, `rate_limit`, `log`, and YAML `telemetry.enabled` are not read by the current HTTP serve path. Unknown YAML keys are not globally rejected by this change; service, role, API key, admin, and telemetry persistence configuration remains in SQLite, with `FAUCET_TELEMETRY=0` as the telemetry opt-out.

## Older candidate versions

See the .1, .2 and .3 release notes retained in the project history and previously delivered archives. This file replaces the stale Windows package changelog and records only the .4 delta.
