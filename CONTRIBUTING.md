# Contributing

Thanks for helping improve Faucet. This repository is the SyntoneTech-maintained fork of [Faucet](https://github.com/faucetdb/faucet). The Go module path, CLI name, REST API and MCP protocol identifiers remain compatible with upstream.

## Development setup

```sh
git clone https://github.com/syntonetech/faucetdb.git
cd faucetdb
cd ui && npm ci && cd ..
make build
make test
```

Use the Go and Node versions declared by the repository's build configuration. The UI uses npm and its checked-in lockfile.

## Workflow

1. Create a topic branch from the repository's default branch.
2. Keep each change focused and include regression coverage for behavior changes.
3. Run the relevant Go and UI checks documented in the README and CI workflow.
4. Open a pull request against this repository. Do not send changes to upstream's repository unless its maintainers request them.

## Project layout

- `cmd/faucet/`: CLI entry point and commands.
- `internal/connector/`: database drivers.
- `internal/config/`: SQLite configuration store and migrations.
- `internal/server/`, `internal/handler/`: HTTP server and REST handlers.
- `internal/rbac/`: authorization rules.
- `internal/mcp/`: MCP server and protocol handlers.
- `internal/knowledge/`: business knowledge types and schema.
- `ui/`: Preact administration interface.

## Reporting issues

Open an issue at [SyntoneTech Faucet](https://github.com/syntonetech/faucetdb/issues) with the Faucet version, database type/version, reproduction steps, and expected behavior. Remove credentials, API keys, private addresses and business data before posting. For vulnerabilities, follow [SECURITY.md](SECURITY.md) and do not file a public issue.

## Releases

Only authorized maintainers create release tags or GitHub releases. The repository workflow builds release assets for this repository; it does not publish to npm, Docker Hub or Homebrew. Candidate builds and their verification records are kept separately from formal releases. Do not reuse upstream's release identity or credentials.

## License

Contributions are licensed under the [MIT License](LICENSE).
