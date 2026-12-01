# Faucet v0.1.15-syntone.2 for Windows

Private enterprise candidate based on Faucet v0.1.15 for Windows amd64. It
contains a standalone `faucet.exe` with the admin UI embedded; Node.js is not
needed on the server. Run `faucet.exe version` to see the source commit.

## Package files

- `faucet.exe`: application
- `Start.bat` and `web.config`: IIS HttpPlatformHandler startup
- `faucet.yaml.example`: secret-free configuration template
- `nginx-location.conf`: reverse proxy template; replace its allowIP include
  path with the site's reviewed ACL
- `checksums.txt` and `sbom.json`: SHA-256 inventory and CycloneDX 1.6 SBOM
- `LICENSE` and `NOTICE`: upstream license and notices

## Install

1. Copy package files to `D:\Faucet\Web`; keep existing `Config` and `Data`
   directories and create `Logs` and `Backup` outside `Web` if needed.
2. For a new installation only, copy `faucet.yaml.example` to
   `D:\Faucet\Config\faucet.yaml`. Keep an existing configuration and
   `D:\Faucet\Data\faucet.db`; do not replace them with package files.
3. Install IIS HttpPlatformHandler, create a dedicated 64-bit app pool, and
   grant it Read/Execute on `Web` and Modify only on `Config`, `Data`, and
   `Logs`. Keep production secrets and data outside `Web`.
4. Use the supplied `web.config` and `Start.bat`. The batch file binds Faucet
   to `127.0.0.1` and uses `HTTP_PLATFORM_PORT`; do not launch the exe directly
   through IIS because of the Windows no-console workaround.
5. Configure Nginx with `nginx-location.conf`, update the allowIP include path,
   then run `nginx -t`. The `http2 on` directive requires Nginx 1.25.1+.

## Security and field checks

`/mcp` accepts one valid `X-API-Key`; administrator JWTs are rejected. Keep
Origins empty unless required and explicitly allowlisted. Raw SQL remains
subject to `raw_sql_allowed`, role permissions, and database-native privileges.
The admin JWT secret is read from an already configured environment/YAML value,
then from `D:\Faucet\Data\faucet.db`; if neither exists, Faucet generates and
persists one there. Setting `FAUCET_AUTH_JWT_SECRET` is optional. Keep the data
directory path and its backup stable; do not rotate or replace the secret as
part of this upgrade.
This candidate has only been smoke-tested locally. Before public access, verify
IIS lifecycle, Nginx/TLS/firewall boundaries, MCP/SSE with the actual client,
and SQL Server/PostgreSQL against isolated instances. This package is not
approval to expose the service publicly.
