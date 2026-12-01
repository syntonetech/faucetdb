# Faucet v0.1.15-syntone.1 for Windows

Private enterprise candidate based on Faucet v0.1.15. It is built with
Go 1.27.4 for Windows amd64. The exact source commit and build time are shown
by `faucet.exe version` and recorded in `sbom.json`. The package contains one
standalone `faucet.exe` with the admin UI embedded; Node.js is not required on
the target server.

## Install

1. Copy the package files to `D:\Faucet\Web`.
2. Create `D:\Faucet\Config`, `D:\Faucet\Data`, `D:\Faucet\Logs`, and
   `D:\Faucet\Backup` outside the Web directory.
3. Copy `faucet.yaml.example` to `D:\Faucet\Config\faucet.yaml`.
4. Set `FAUCET_AUTH_JWT_SECRET` in a protected machine or application-pool
   environment. Do not put production credentials in the Web directory.
5. Install IIS HttpPlatformHandler and configure a dedicated `Faucet` app pool
   as described in `WINDOWS-DEPLOYMENT.md`.
6. Copy `web.config` and `Start.bat` to `D:\Faucet\Web`.
7. Configure Nginx with `nginx-location.conf`, replace its allowIP include
   path with the site's existing reviewed ACL, then run `nginx -t`.

The package deliberately contains no database configuration, API key, admin
password, JWT secret, production SQLite database, or test credential.

## Security behavior

`/mcp` accepts exactly one valid `X-API-Key`; administrator JWTs are rejected.
Configure a least-privilege role and database account before exposing the
endpoint. CORS and browser Origins are disabled unless explicitly allowlisted.
Raw SQL remains subject to the service's existing `raw_sql_allowed` setting,
role permissions, and the database account's native privileges.

This is a deployment candidate, not approval to expose the service publicly.
Complete all gates in the accompanying Windows/Nginx field checklist first.

## Integrity and upstream license

Verify `faucet.exe` using `checksums.txt`. `sbom.json` is the CycloneDX 1.6
dependency inventory. This fork retains the upstream MIT license in `LICENSE`.
