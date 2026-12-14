# Read-only preflight; does not install ARR, enable proxy, alter bindings, or rewrite web.config.
[CmdletBinding()]
param(
  [Parameter(Mandatory)][ValidateNotNullOrEmpty()][string]$SiteName,
  [Parameter(Mandatory)][ValidatePattern('^[A-Za-z][A-Za-z0-9_-]{3,60}$')][string]$ServiceName,
  [Parameter(Mandatory)][ValidatePattern('^[A-Za-z]:\\')][string]$ServiceRoot,
  [ValidateRange(1,65535)][int]$Port=8081
)
$ErrorActionPreference='Stop'
$appcmd=Join-Path $env:windir 'System32\inetsrv\appcmd.exe'
if(!(Test-Path -LiteralPath $appcmd)){throw 'IIS Server management tools are unavailable.'}
$sites=& $appcmd list site /text:name
if($LASTEXITCODE -ne 0 -or $SiteName -cnotin $sites){throw "Exact IIS site not found: $SiteName"}
$svc=Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"
if(!$svc){throw "Exact Faucet service not found: $ServiceName"}
$root=[IO.Path]::GetFullPath($ServiceRoot).TrimEnd('\')
$path=$svc.PathName.Trim('"')
if($path -ne (Join-Path $root 'service.exe')){throw 'Service executable path differs from the supplied target.'}
$listeners=Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue
$hosted=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\InetStp' -ErrorAction SilentlyContinue
$modules=& $appcmd list modules /text:name
[pscustomobject]@{
  site=$SiteName
  service=$svc.Name
  state=$svc.State
  startMode=$svc.StartMode
  account=$svc.StartName
  serviceWrapper=$path
  configuredPort=$Port
  listeners=@($listeners | Select-Object LocalAddress,LocalPort,OwningProcess)
  iisVersion=$hosted.MajorVersion
  arrModulePresent=($modules -contains 'ApplicationRequestRouting')
  urlRewriteModulePresent=($modules -contains 'RewriteModule')
  findings='Read-only inventory only; validate exact site bindings, authentication, request filters, global ARR settings, and other IIS sites separately.'
} | ConvertTo-Json -Depth 5
