#requires -Version 7.2
#requires -RunAsAdministrator
[CmdletBinding()]
param(
 [Parameter(Mandatory)][ValidateSet('Install','Start','Stop','Restart','Uninstall','Upgrade','Rollback','Status')][string]$Action,
 [Parameter(Mandatory)][ValidatePattern('^[A-Za-z][A-Za-z0-9_-]{3,60}$')][string]$ServiceName,
 [Parameter(Mandatory)][string]$Target,
 [string]$WinSW,[string]$Exe,[string]$Config,
 [ValidatePattern('^[A-Fa-f0-9]{64}$')][string]$ExeSHA256,
 [ValidateRange(1024,65535)][int]$Port,
 [ValidateRange(16,102400)][int]$LogKB=10240
)
$ErrorActionPreference='Stop'
$pin='ebe20e08107b2bb0b27125d22aee432018b1a55f33fb2f4d9acc678328d0515b'
if($Target -notmatch '^[a-zA-Z]:\\' -or $Target.Substring(2) -match '[:%"]'){throw 'Explicit local path required'}
$root=[IO.Path]::GetFullPath($Target).TrimEnd('\')
if($root.Length -lt 5){throw 'Invalid root'}
for($d=[IO.DirectoryInfo]$root;$null -ne $d;$d=$d.Parent){
 if($d.Exists -and ($d.Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Reparse point rejected'}
}
$wrapper=Join-Path $root 'service.exe'
$bin=Join-Path $root 'faucet.exe'
$marker=Join-Path $root 'instance.json'
function Get-FaucetSCM {Get-CimInstance Win32_Service -Filter "Name='$ServiceName'"}
function Test-FaucetFile($file,$digest){
 if(!$file -or !$digest -or (Get-FileHash -LiteralPath $file).Hash -ne $digest){throw 'File integrity check failed'}
}
function Invoke-FaucetWrapper($verb){
 & $wrapper $verb
 if($LASTEXITCODE){throw "WinSW $verb failed"}
}
function Set-FaucetAccess($path,[string[]]$rules){
 & icacls.exe $path /inheritance:r /grant:r @rules | Out-Null
 if($LASTEXITCODE){throw 'ACL failed'}
}
function Stop-FaucetInstance {
 $s=Get-Service -Name $ServiceName
 if($s.Status -ne 'Stopped'){ $s.Stop();$s.WaitForStatus('Stopped',[TimeSpan]::FromSeconds(60)) }
 if(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'"|Where-Object ExecutablePath -eq $bin){throw 'Process still alive'}
}
function Start-FaucetInstance {
 if((Get-Service $ServiceName).Status -ne 'Running'){
 if(Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue){throw 'Port in use'}
 Start-Service -Name $ServiceName
 }
 for($attempt=0;$attempt -lt 40;$attempt++){
  try{
   $listener=Get-NetTCPConnection -State Listen -LocalPort $port -LocalAddress 127.0.0.1 -ErrorAction Stop
   if((Get-Process -Id $listener.OwningProcess).Path -eq $bin -and (Invoke-WebRequest "http://127.0.0.1:$port/healthz" -NoProxy -TimeoutSec 2).StatusCode -eq 200){return}
  }catch{}
  Start-Sleep -Milliseconds 400
 }
 throw 'Instance did not become healthy'
}
$scm=Get-FaucetSCM
if($Action -eq 'Install'){
 if((Get-ItemPropertyValue 'HKLM:\SOFTWARE\Microsoft\NET Framework Setup\NDP\v4\Full' Release) -lt 394802){throw 'WinSW.NET462 requires .NET Framework 4.6.2 or later'}
 if(!$Port -or !$Config -or $scm -or (Test-Path -LiteralPath $root)){throw 'Specify unused service, new directory, port and configuration'}
 Test-FaucetFile $WinSW $pin
 Test-FaucetFile $Exe $ExeSHA256
 if(Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue){throw 'Port in use'}
 $null=New-Item -ItemType Directory -Path $root
 $admin=@('*S-1-5-32-544:(OI)(CI)F','*S-1-5-18:(OI)(CI)F')
 Set-FaucetAccess $root ($admin+'*S-1-5-19:(OI)(CI)RX')
 foreach($dir in 'Data','Logs'){
  $path=Join-Path $root $dir
  $null=New-Item -ItemType Directory -Path $path
  Set-FaucetAccess $path ($admin+'*S-1-5-19:(OI)(CI)M')
 }
 Copy-Item -LiteralPath $WinSW -Destination $wrapper
 Copy-Item -LiteralPath $Exe -Destination $bin
 Copy-Item -LiteralPath $Config -Destination "$root\faucet.yaml"
 Test-FaucetFile $wrapper $pin
 Test-FaucetFile $bin $ExeSHA256
 $xml=[IO.File]::ReadAllText("$PSScriptRoot\WinSW.template.xml").Replace('@NAME@',$ServiceName).Replace('@PORT@',[string]$port).Replace('@LOGKB@',[string]$LogKB)
 [IO.File]::WriteAllText("$root\service.xml",$xml)
 @{service=$ServiceName;root=$root;port=$port;xml=(Get-FileHash "$root\service.xml").Hash}|ConvertTo-Json|Set-Content -LiteralPath $marker
 Invoke-FaucetWrapper install
 return
}
$instance=Get-Content -LiteralPath $marker -Raw|ConvertFrom-Json
if(!$scm -or $instance.root -ne $root -or $instance.service -ne $ServiceName -or $scm.PathName.Trim('"') -ne $wrapper){throw 'Instance or binary path mismatch'}
Test-FaucetFile $wrapper $pin
Test-FaucetFile "$root\service.xml" $instance.xml
$port=$instance.port
switch($Action){
 'Status' {$scm|Select-Object Name,StartMode,StartName,State,ProcessId,PathName}
 'Start' {Start-FaucetInstance}
 'Stop' {Stop-FaucetInstance}
 'Restart' {Stop-FaucetInstance;Start-FaucetInstance}
 'Uninstall' {Stop-FaucetInstance;Invoke-FaucetWrapper uninstall}
 {$_ -in 'Upgrade','Rollback'} {
  if($Action -eq 'Rollback'){$Exe="$root\previous.exe"}
  Test-FaucetFile $Exe $ExeSHA256
  $next=Join-Path $root ('stage-'+[guid]::NewGuid()+'.exe')
  Copy-Item -LiteralPath $Exe -Destination $next
  Test-FaucetFile $next $ExeSHA256
  Stop-FaucetInstance
  [IO.File]::Replace($next,$bin,"$root\previous.exe")
  try{Start-FaucetInstance}catch{
   Stop-FaucetInstance
   [IO.File]::Replace("$root\previous.exe",$bin,"$root\failed.exe")
   Start-FaucetInstance
   throw
  }
 }
}
