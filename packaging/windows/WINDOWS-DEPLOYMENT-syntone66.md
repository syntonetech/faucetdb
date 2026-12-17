# Faucet v0.1.15-syntone.6.6-rc3 Windows x64 candidate

This package is for isolated review and installation testing. It is not formally released and is not approved for production deployment.

## Verify and install

1. Verify the EXE or ZIP SHA-256 against its adjacent `.sha256` file and `checksums.txt`.
2. Extract to a new isolated test directory. Keep `.6.6` RC1, RC2, and all formal releases untouched.
3. Copy and review `faucet.yaml.example`; provide a separate test data directory and test credentials.
4. If testing behind a proxy, set `server.trusted_proxies` (or `FAUCET_SERVER_TRUSTED_PROXIES`) to the exact IP addresses or CIDRs of the direct TCP peers seen by Go. The default is empty and forwarding headers are ignored. Confirm the proxy overwrites or removes client-supplied `Forwarded` and `X-Forwarded-*` headers before trusting it.
5. Start the candidate from the isolated directory. Confirm `faucet version --json` reports `v0.1.15-syntone.6.6-rc3`, `windows`, and `amd64`.
6. Use an isolated SQLite database. Confirm the admin interface, scoped REST read, MCP initialize/tools/list/CallTool, role reassignment, revocation, and audit records.

## SQLite migration

RC3 adds no SQLite migration. It retains the additive SQLite v11 objects from RC1/RC2 (`role_revisions` and `system_rbac_audit`) and does not rewrite roles, access rules, or API key state. Existing roles and keys remain compatible. Keep a complete SQLite backup before testing upgrades.

## Proxy endpoint metadata

The MCP configuration UI builds the public URL from the browser's current origin. The system MCP-info API derives its endpoint from direct TLS or proxy headers, but only when the Go process's immediate remote peer matches `server.trusted_proxies`. The application does not infer trust from `X-Forwarded-Proto`, `X-Forwarded-Host`, or `Forwarded` alone. In IIS/HttpPlatformHandler deployments, identify the address that actually connects to the Go child process; do not assume the public Nginx address is the direct peer.

## Scope

The candidate builder only builds, packages, scans, and smoke-checks local artifacts. It does not stop services, change IIS or Nginx, create a Windows service, publish a GitHub release, create a tag, or deploy to production.

