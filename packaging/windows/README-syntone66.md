# Faucet v0.1.15-syntone.6.6-rc1 for Windows x64

This is a SyntoneTech Windows x64 release candidate for isolated review and installation testing. It is not a formal release and must not be deployed to production under this candidate authorization.

Faucet exposes SQL data sources through REST and MCP. The administration UI is embedded in `faucet.exe`; Node.js is not required on the target machine. The package includes `Start.bat`, `web.config`, and `nginx-faucet.conf` as examples. Review all paths and security settings before using them.

The ZIP contains the executable, configuration example, schema and business-knowledge documentation, bundled licenses, changelog, checksums, build record, and CycloneDX SBOMs. Verify the adjacent `.sha256` file before installation.

See `WINDOWS-DEPLOYMENT.md` for isolated validation and `UPGRADE-AND-ROLLBACK.md` for backup and rollback steps. This candidate does not install IIS, HttpPlatformHandler, Nginx, or a Windows service.

