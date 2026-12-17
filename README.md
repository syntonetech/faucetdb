# Faucet

**English** | [简体中文](README.zh-CN.md)

Faucet turns SQL databases into a REST API and an [MCP](https://modelcontextprotocol.io/) server. It includes an administration UI, role-based access control (RBAC), API keys, and a business knowledge catalog for database context.

This repository is the SyntoneTech-maintained fork of [faucetdb/faucet](https://github.com/faucetdb/faucet). The Go module path, `faucet` CLI, REST routes, and MCP tool and resource identifiers remain compatible with upstream. Fork-specific code and releases are maintained here.

> **Release status:** the latest formal SyntoneTech release is `v0.1.15-syntone.6.4`. The `v0.1.15-syntone.6.5` work is a development candidate until maintainers approve and publish a formal release. See [releases](https://github.com/syntonetech/faucetdb/releases) for available assets; the published `.6.4` binary package targets Windows x64.

## Features

- **SQL to REST:** expose database objects through JSON endpoints, with filtering, sorting, pagination, batch writes, and per-service OpenAPI documents.
- **MCP server:** provide schema discovery, table queries, permitted writes, optional raw SQL, and permission-filtered business knowledge over Streamable HTTP or local stdio.
- **RBAC and API keys:** grant per-role access to services, objects, and operations. API keys inherit their role's permissions; administrators use a separate session.
- **Business knowledge:** manage data source, table and view, column, relationship, and business rule/query knowledge. Review, search, import, and export knowledge with stable JSON schema and API codes.
- **Data source governance:** configure read-only access, connection pools, timeouts, CORS and MCP origin/host policies, and optional schema contracts.
- **Bilingual administration UI:** choose English or Simplified Chinese, or follow the browser language.
- **Single Go server:** the UI is embedded into the server binary after building the frontend.

## Supported databases

PostgreSQL, MySQL, MariaDB (through the MySQL connector), Microsoft SQL Server, Oracle, Snowflake, and SQLite. Driver features and schema discovery vary by database.

## Quick start with Docker Compose

The repository's root `docker-compose.yml` builds the image from the checked-out source and starts a local PostgreSQL demo database. It is for local evaluation; change its example credentials and configuration before using a production deployment.

```sh
git clone https://github.com/syntonetech/faucetdb.git
cd faucetdb
docker compose up --build -d
```

Open [http://localhost:8080](http://localhost:8080), create the first administrator, then add the demo PostgreSQL service in the administration UI with host `postgres`, port `5432`, database `demo`, username `faucet`, and password `faucet`. These are local demo values only. The compose file also publishes PostgreSQL on localhost for local tools. Stop it with `docker compose down`; add `-v` only when you also want to remove the demo database and Faucet data volumes.

There is no SyntoneTech prebuilt Docker, npm, or Homebrew package. Docker Compose builds from source. Do not use upstream distribution packages as a substitute for this fork.

## Install a release binary

Download only from the [SyntoneTech GitHub Releases page](https://github.com/syntonetech/faucetdb/releases). The latest formal `.6.4` release provides Windows x64 assets. Verify the SHA-256 sidecar before running an executable. Other target platforms can be built from source; no fork release asset for them is currently listed.

On Windows, extract the release ZIP, review `WINDOWS-DEPLOYMENT.md`, and run `faucet.exe serve`. For a local test, open `http://localhost:8080`. Protect the data directory and do not expose the administration UI directly to an untrusted network.

## Build from source

Requirements: Go 1.27.4 or later and Node.js with npm. Build the UI first so its assets are embedded in the Go binary.

```sh
git clone https://github.com/syntonetech/faucetdb.git
cd faucetdb
cd ui
npm ci
npm run build
cd ..
go build -o faucet ./cmd/faucet
./faucet serve
```

On Windows PowerShell, build with `go build -o faucet.exe ./cmd/faucet`, then run `./faucet.exe serve`. The server listens on port `8080` by default. Use `faucet serve --help` for host, port, foreground, and data-directory options. `--data-dir` selects the directory for Faucet's SQLite configuration database; the default is the user's `.faucet` directory.

## First setup and database configuration

When no administrator exists, visit the local UI to create one. You can also use `faucet admin create`. Add a database in the UI or with the CLI. Keep database credentials in the protected Faucet configuration store and host configuration in a file or environment variables as described in [`packaging/windows/faucet.yaml.example`](packaging/windows/faucet.yaml.example).

The admin UI serves as the operational guide for services, roles, API keys, schema, business knowledge, and MCP setup. Language can be switched from Settings.

## REST API

The service API uses `X-API-Key` authentication. A key's role must allow the requested service, object, and operation. A typical read request is:

```sh
curl -H 'X-API-Key: YOUR_API_KEY' \
  'http://localhost:8080/api/v1/my_database/_table/Customers?limit=25'
```

The combined OpenAPI document is at `/openapi.json`; each configured database exposes its own document at `/api/v1/{service}/_doc`. Table operations are under `/api/v1/{service}/_table/{table}`. See the UI's API Explorer for available endpoints and request examples.

### Filter syntax

Filters use parameterized SQL-style expressions. Supported operators include comparisons, `AND`/`OR`, `IN`, `LIKE`, `IS NULL`, `BETWEEN`, and `CONTAINS` (substring search). For example:

```text
status = 'active' AND age >= 21
name IN ('Lee', 'Wang')
email IS NOT NULL
```

Values are sent as bound parameters. Table and column names are validated against the connected schema and the caller's role permissions.

## MCP clients

`faucet serve` exposes a Streamable HTTP MCP endpoint at `/mcp` on the same port as the REST API. The MCP setup page shows a URL and client examples. Clients authenticate with an API key in `X-API-Key`; use a key with only the required role permissions.

Example HTTP client configuration:

```json
{
  "servers": {
    "faucet": {
      "type": "http",
      "url": "https://your-host.example/mcp",
      "headers": { "X-API-Key": "YOUR_API_KEY" }
    }
  }
}
```

For a local MCP client that can launch Faucet, use `"command": "faucet"` and `"args": ["mcp"]`; see [`examples/mcp-stdio-config.json`](examples/mcp-stdio-config.json). **Stdio mode runs with local administrator rights and bypasses API-key role restrictions.** Use it only where that privilege is intended. ChatGPT OAuth connectors are not supported; the MCP setup page documents the available Custom GPT and developer API options.

## Business knowledge

Business knowledge is stored with Faucet's SQLite configuration data and can be managed from the Business Knowledge page. It supports review status, search and filtering, related object and column targets, JSON import/export, and schema drift checks. MCP knowledge search and retrieval apply `_knowledge` and related schema permissions. SQL and query artifacts are documentation; they are never executed by the knowledge tools.

The knowledge JSON Schema and example are in [`internal/knowledge`](internal/knowledge). The internal type codes and JSON/API contract are stable; user-facing labels are localized.

## Data source governance

Faucet keeps data-source configuration separate from the target databases. Per-service options include read-only mode, connection pool settings and operation timeouts. The admin API also supports schema contract locking and drift review. MCP requests have body-size, origin, host, response-size, and authorization checks. See the Settings, Data Sources, Roles, and Schema pages for the current controls.

## Configuration and data

Faucet's SQLite configuration database stores administrators, roles, API keys, service definitions, business knowledge, and related settings. Back up the entire data directory before upgrading or changing binaries. YAML and `FAUCET_*` environment variables configure server-level options; `--config` and `--data-dir` select their paths.

The first-run UI creates the administrator. For unattended setup, use `faucet admin create` and protect the resulting credentials. Use TLS at a trusted reverse proxy for remote access, keep the data directory writable only by the Faucet service account, and avoid exposing raw SQL to roles that do not require it.

## Upgrade and rollback

1. Stop Faucet and back up its entire data directory, including the SQLite database and any sidecar files.
2. Verify the new binary's published SHA-256 value and review its release notes.
3. Replace the binary and start Faucet. Allow its configuration database migrations to complete.
4. Check the UI, database connections, roles, API keys, and MCP client access.

To roll back, stop the new process and restore both the previous binary and the matching pre-upgrade data-directory backup. Do not pair an older binary with a database already migrated by a newer version.

## Build and release process

CI runs Go tests, race checks, vet, lint, UI type checking, and frontend builds. Windows x64 candidates are built separately with a versioned PowerShell script under `packaging/windows`; the candidate directory includes SHA-256 files, CycloneDX SBOMs, and a build record. A formal release requires an authorized maintainer to create a tag and publish through this repository's GitHub workflow. This fork does not publish to upstream's npm, Docker, or Homebrew channels.

## Security and privacy

- Use API keys with the smallest practical role. Keep administrator sessions separate from application credentials.
- Row-level filter values on role rules are stored but are not enforced; do not use them to isolate rows or enforce data security.
- Do not place credentials, real database connection strings, or private data in issues, examples, or configuration files committed to Git.
- MCP stdio uses administrator permissions. Remote MCP and REST access should use API keys and TLS.
- SyntoneTech release builds do not enable PostHog telemetry. The source retains the optional upstream telemetry code path; see [`TELEMETRY.md`](TELEMETRY.md).
- Report vulnerabilities privately using the process in [`SECURITY.md`](SECURITY.md).

## License and upstream attribution

Faucet is distributed under the MIT License; see [`LICENSE`](LICENSE), the [third-party license inventory](THIRD-PARTY-LICENSES.csv), and the original license texts under [`licenses/`](licenses/). This fork is based on the upstream [faucetdb/faucet](https://github.com/faucetdb/faucet) project. Upstream copyright and license notices are preserved.
