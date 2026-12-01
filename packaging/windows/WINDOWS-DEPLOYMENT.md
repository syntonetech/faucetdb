# Windows IIS and Nginx deployment notes

Target layout:

```text
D:\Faucet\
  Web\      faucet.exe, web.config, Start.bat
  Config\   faucet.yaml and protected secrets outside Web
  Data\     Faucet SQLite configuration database
  Logs\     HttpPlatformHandler stdout/stderr logs
  Backup\   pre-upgrade copies
```

`Start.bat` uses the previously field-validated stdin redirection workaround
for modernc's Windows no-console initialization. It binds Faucet to
`127.0.0.1` and uses HttpPlatformHandler's dynamic `HTTP_PLATFORM_PORT`.
The package was smoke-tested locally with `cmd.exe` and `stdin=NUL`; IIS itself
was not available for this run.

Create the app pool as an administrator (review before applying to a live
server):

```powershell
Import-Module WebAdministration
New-WebAppPool -Name Faucet
Set-ItemProperty IIS:\AppPools\Faucet -Name managedRuntimeVersion -Value ''
Set-ItemProperty IIS:\AppPools\Faucet -Name enable32BitAppOnWin64 -Value $false
Set-ItemProperty IIS:\AppPools\Faucet -Name startMode -Value AlwaysRunning
Set-ItemProperty IIS:\AppPools\Faucet -Name processModel.idleTimeout -Value ([TimeSpan]::Zero)
Set-ItemProperty IIS:\AppPools\Faucet -Name recycling.disallowOverlappingRotation -Value $true
Set-ItemProperty IIS:\AppPools\Faucet -Name recycling.periodicRestart.time -Value ([TimeSpan]::Zero)
```

Grant Modify only to the application-pool identity on writable directories;
grant Read/Execute on Web. Do not grant it broad access to the server:

```powershell
icacls D:\Faucet\Web /grant 'IIS AppPool\Faucet:(OI)(CI)RX'
icacls D:\Faucet\Config /grant 'IIS AppPool\Faucet:(OI)(CI)M'
icacls D:\Faucet\Data /grant 'IIS AppPool\Faucet:(OI)(CI)M'
icacls D:\Faucet\Logs /grant 'IIS AppPool\Faucet:(OI)(CI)M'
icacls D:\Faucet\Backup /inheritance:r
```

Store `FAUCET_AUTH_JWT_SECRET` in a protected machine/app-pool environment and
restart the pool after changing it. The example Faucet config leaves CORS and
MCP Origins empty and telemetry off. No API keys, DB DSNs, admin passwords, or
JWT secrets belong in this package.

Nginx publishes exact `/mcp` and applies the existing allowIP ACL to all other
paths. The sample references `D:/Nginx/conf/allowIP.conf`; replace this with
the actual reviewed ACL file on the Nginx host. The source tree contained no
copy of the production ACL, so no client CIDRs have been guessed. The `http2
on` directive requires Nginx 1.25.1 or newer.

Field gates: `nginx -t`; confirm management routes and `/mcp/` are blocked
from public networks; validate HTTPS; exercise API-key MCP initialize,
tools/list, tools/call, resources and SSE; verify direct access to
`10.0.70.221:80` is blocked from outside the proxy network; stop, restart and
recycle app pool; reboot; confirm SQLite persists; inspect logs for secrets.
