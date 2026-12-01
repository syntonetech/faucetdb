# Security notes

This is a private enterprise fork candidate. Do not publish this package,
repository, or its non-public security findings. Report issues through the
organization's internal security response channel.

Before deployment, use a dedicated least-privilege API key and database
account, keep the Faucet port bound to loopback, restrict management routes by
the existing Nginx allowIP policy, and protect `Config`, `Data`, and `Logs`
with NTFS ACLs. Never send an administrator JWT to `/mcp`.

This package has not been installed into the production IIS or Nginx systems.
The on-site checklist and release-gate status are in the Development reports.
