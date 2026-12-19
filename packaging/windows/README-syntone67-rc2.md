# Faucet v0.1.15-syntone.6.7-rc2 for Windows x64

This candidate is for isolated review and installation testing. It is not a formal release and is not approved for production deployment.

Faucet exposes SQL data sources through REST and MCP. The admin UI is embedded in `faucet.exe`; Node.js is not required on the target machine. This candidate improves role permission catalog explanations, comparison, raw rule management, and permission previews. See `CHANGELOG.md` for details. The archive includes configuration examples, the business knowledge schema and example, bundled third-party license material, checksums, build record, and separate runtime and build/development CycloneDX SBOMs.

Verify the adjacent `.sha256` sidecar and every entry in `checksums.txt` before testing. Use a copied configuration and isolated data directory. Read `WINDOWS-DEPLOYMENT.md` and `UPGRADE-AND-ROLLBACK.md` first. This candidate does not install IIS, HttpPlatformHandler, Nginx, or a Windows service.
