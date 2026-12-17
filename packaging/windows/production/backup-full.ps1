[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$AppRoot,
    [Parameter(Mandatory = $true)][string]$ConfigRoot,
    [Parameter(Mandatory = $true)][string]$DataRoot,
    [Parameter(Mandatory = $true)][string]$StartBatPath,
    [Parameter(Mandatory = $true)][string]$WebConfigPath,
    [Parameter(Mandatory = $true)][string]$NginxConfigPath,
    [Parameter(Mandatory = $true)][string]$BackupRoot,
    [string[]]$AdditionalDeploymentFiles = @(),
    [switch]$ConfirmServiceStopped
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if (-not $ConfirmServiceStopped) { throw 'Confirm the IIS app pool was stopped and Faucet exited, then pass -ConfirmServiceStopped.' }

function Get-FullPath([string]$Path) { [IO.Path]::GetFullPath($Path) }
function Assert-Path([string]$Path, [string]$Kind) {
    if (-not (Test-Path -LiteralPath $Path -PathType $Kind)) { throw "Required $Kind is missing: $Path" }
}
function Test-PathOverlap([string]$Left, [string]$Right) {
    $a = (Get-FullPath $Left).TrimEnd('\') + '\'
    $b = (Get-FullPath $Right).TrimEnd('\') + '\'
    return $a.StartsWith($b,[StringComparison]::OrdinalIgnoreCase) -or $b.StartsWith($a,[StringComparison]::OrdinalIgnoreCase)
}
function Assert-NoOverlaps([string[]]$Paths) {
    for ($i=0; $i -lt $Paths.Count; $i++) {
        for ($j=$i+1; $j -lt $Paths.Count; $j++) {
            if (Test-PathOverlap $Paths[$i] $Paths[$j]) { throw "App/Config/Data backup roots overlap: $($Paths[$i]) and $($Paths[$j])" }
        }
    }
}
function Copy-DirectoryContents([string]$Source, [string]$Destination) {
    New-Item -ItemType Directory -Path $Destination | Out-Null
    foreach ($item in @(Get-ChildItem -LiteralPath $Source -Force -ErrorAction Stop)) {
        Copy-Item -LiteralPath $item.FullName -Destination $Destination -Recurse -Force -ErrorAction Stop
    }
}
function Get-ManifestRecords([string]$Root) {
    $records = @()
    foreach ($file in @(Get-ChildItem -LiteralPath $Root -File -Force -Recurse -ErrorAction Stop | Sort-Object FullName)) {
        if ($file.Name -eq 'SHA256SUMS.json' -and $file.DirectoryName -eq $Root) { continue }
        $relative = $file.FullName.Substring($Root.Length).TrimStart([char[]]@('\','/')).Replace('\','/')
        $records += [pscustomobject]@{
            path = $relative
            bytes = [int64]$file.Length
            sha256 = (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant()
        }
    }
    return $records
}
function New-AclRecord([string]$Path, [string]$RootName, [string]$RelativePath) {
    $acl = Get-Acl -LiteralPath $Path -ErrorAction Stop
    $sddl = $acl.GetSecurityDescriptorSddlForm([Security.AccessControl.AccessControlSections]::Access)
    return [pscustomobject]@{ root=$RootName; relative_path=$RelativePath; access_sddl=$sddl }
}
function Get-AclTreeRecords([string]$Source, [string]$RootName) {
    $root = Get-FullPath $Source
    $records = @((New-AclRecord $root $RootName ''))
    foreach ($item in @(Get-ChildItem -LiteralPath $root -Force -Recurse -ErrorAction Stop | Sort-Object FullName)) {
        $relative = $item.FullName.Substring($root.Length).TrimStart([char[]]@('\','/'))
        $records += New-AclRecord $item.FullName $RootName $relative
    }
    return $records
}

foreach ($path in @($AppRoot,$ConfigRoot,$DataRoot)) { Assert-Path $path Container }
foreach ($path in @($StartBatPath,$WebConfigPath,$NginxConfigPath)) { Assert-Path $path Leaf }
Assert-Path (Join-Path $AppRoot 'faucet.exe') Leaf
Assert-Path (Join-Path $DataRoot 'faucet.db') Leaf
foreach ($path in $AdditionalDeploymentFiles) { Assert-Path $path Leaf }
Assert-NoOverlaps @($AppRoot,$ConfigRoot,$DataRoot)
$deploymentPaths = @($StartBatPath,$WebConfigPath,$NginxConfigPath) + @($AdditionalDeploymentFiles)
$seenDeploymentPaths = @{}
foreach ($path in $deploymentPaths) {
    $fullPath = Get-FullPath $path
    if ($seenDeploymentPaths.ContainsKey($fullPath)) { throw "Deployment file is listed more than once: $fullPath" }
    $seenDeploymentPaths[$fullPath] = $true
}
if (Test-Path -LiteralPath $BackupRoot) { throw "BackupRoot already exists; choose a new immutable backup path: $BackupRoot" }
$parent = Split-Path -Parent (Get-FullPath $BackupRoot)
Assert-Path $parent Container
foreach ($source in @($AppRoot,$ConfigRoot,$DataRoot)) {
    if (Test-PathOverlap $BackupRoot $source) { throw "BackupRoot must be separate from all source directories: $source" }
}

$processes = @(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" -ErrorAction Stop)
$appPrefix = (Get-FullPath $AppRoot).TrimEnd('\') + '\'
foreach ($process in $processes) {
    if ([string]::IsNullOrWhiteSpace([string]$process.ExecutablePath)) { throw 'Cannot identify every faucet.exe process. Run elevated and verify manually before backup.' }
    if (([string]$process.ExecutablePath).StartsWith($appPrefix,[StringComparison]::OrdinalIgnoreCase)) {
        throw "Faucet is still running from AppRoot (PID $($process.ProcessId)); do not copy an open SQLite database."
    }
}

New-Item -ItemType Directory -Path $BackupRoot | Out-Null
$backup = Get-FullPath $BackupRoot
$failedMarker = Join-Path $backup 'BACKUP_INCOMPLETE.txt'
try {
    $acl = Get-Acl -LiteralPath $backup
    $acl.SetAccessRuleProtection($true,$false)
    foreach ($entry in @($acl.Access)) { [void]$acl.RemoveAccessRuleAll($entry) }
    $principals = @(
        [Security.Principal.WindowsIdentity]::GetCurrent().User,
        [Security.Principal.SecurityIdentifier]::new('S-1-5-18'),
        [Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
    )
    foreach ($principal in $principals) {
        $rule = [Security.AccessControl.FileSystemAccessRule]::new(
            $principal,
            [Security.AccessControl.FileSystemRights]::FullControl,
            [Security.AccessControl.InheritanceFlags]::ContainerInherit -bor [Security.AccessControl.InheritanceFlags]::ObjectInherit,
            [Security.AccessControl.PropagationFlags]::None,
            [Security.AccessControl.AccessControlType]::Allow
        )
        $acl.AddAccessRule($rule)
    }
    Set-Acl -LiteralPath $backup -AclObject $acl

    Copy-DirectoryContents $AppRoot (Join-Path $backup 'App')
    Copy-DirectoryContents $ConfigRoot (Join-Path $backup 'Config')
    Copy-DirectoryContents $DataRoot (Join-Path $backup 'Data')
    $deployRoot = Join-Path $backup 'Deployment'
    New-Item -ItemType Directory -Path $deployRoot | Out-Null
    Copy-Item -LiteralPath $StartBatPath -Destination (Join-Path $deployRoot 'Start.bat') -Force
    Copy-Item -LiteralPath $WebConfigPath -Destination (Join-Path $deployRoot 'web.config') -Force
    Copy-Item -LiteralPath $NginxConfigPath -Destination (Join-Path $deployRoot 'nginx-faucet.conf') -Force
    $additionalMap = @()
    $aclRecords = @()
    $aclRecords += Get-AclTreeRecords $AppRoot 'App'
    $aclRecords += Get-AclTreeRecords $ConfigRoot 'Config'
    $aclRecords += Get-AclTreeRecords $DataRoot 'Data'
    $aclRecords += New-AclRecord $StartBatPath 'DeploymentStart' ''
    $aclRecords += New-AclRecord $WebConfigPath 'DeploymentWebConfig' ''
    $aclRecords += New-AclRecord $NginxConfigPath 'DeploymentNginx' ''
    $additionalRoot = Join-Path $deployRoot 'Additional'
    if ($AdditionalDeploymentFiles.Count -gt 0) { New-Item -ItemType Directory -Path $additionalRoot | Out-Null }
    for ($i=0; $i -lt $AdditionalDeploymentFiles.Count; $i++) {
        $sourcePath = Get-FullPath $AdditionalDeploymentFiles[$i]
        $relative = ('Deployment/Additional/{0:D3}-{1}' -f $i,[IO.Path]::GetFileName($sourcePath))
        $aclRootName = ('Additional{0:D3}' -f $i)
        $destination = Join-Path $backup ($relative.Replace('/',[IO.Path]::DirectorySeparatorChar))
        Copy-Item -LiteralPath $sourcePath -Destination $destination -Force
        $additionalMap += [pscustomobject]@{ source_path=$sourcePath; backup_relative_path=$relative; acl_root=$aclRootName }
        $aclRecords += New-AclRecord $sourcePath $aclRootName ''
    }
    $aclManifest = [ordered]@{
        format = 'faucet.backup.acl-manifest'
        manifest_version = '1.0.0'
        access_section = 'DACL only; owner/group are not changed by restore'
        records = @($aclRecords)
    }
    [IO.File]::WriteAllText((Join-Path $backup 'acl-manifest.json'),($aclManifest | ConvertTo-Json -Depth 8),(New-Object Text.UTF8Encoding($false)))

    $map = [ordered]@{
        format = 'faucet.production-backup-map'
        map_version = '1.0.0'
        created_utc = [DateTimeOffset]::UtcNow.ToString('o')
        baseline = 'v0.1.15-syntone.6.4'
        app_root = Get-FullPath $AppRoot
        config_root = Get-FullPath $ConfigRoot
        data_root = Get-FullPath $DataRoot
        start_bat_path = Get-FullPath $StartBatPath
        web_config_path = Get-FullPath $WebConfigPath
        nginx_config_path = Get-FullPath $NginxConfigPath
        additional_deployment_files = @($additionalMap)
    }
    [IO.File]::WriteAllText((Join-Path $backup 'backup-map.json'),($map | ConvertTo-Json -Depth 5),(New-Object Text.UTF8Encoding($false)))

    $records = @(Get-ManifestRecords $backup)
    if ($records.Count -eq 0) { throw 'Backup contains no files.' }
    $manifest = [ordered]@{
        format = 'faucet.backup.sha256-manifest'
        manifest_version = '1.0.0'
        created_utc = [DateTimeOffset]::UtcNow.ToString('o')
        backup_label = Split-Path -Leaf $backup
        file_count = $records.Count
        files = $records
    }
    $manifestPath = Join-Path $backup 'SHA256SUMS.json'
    [IO.File]::WriteAllText($manifestPath,($manifest | ConvertTo-Json -Depth 8),(New-Object Text.UTF8Encoding($false)))

    $actual = @(Get-ManifestRecords $backup)
    if ($actual.Count -ne $records.Count) { throw 'Copied backup file count changed during verification.' }
    $actualByPath = @{}
    foreach ($entry in $actual) { $actualByPath[$entry.path] = $entry }
    foreach ($expected in $records) {
        if (-not $actualByPath.ContainsKey($expected.path) -or $actualByPath[$expected.path].sha256 -ne $expected.sha256 -or $actualByPath[$expected.path].bytes -ne $expected.bytes) {
            throw "Backup verification failed for $($expected.path)"
        }
    }
    Write-Output ("Verified full .6.4 backup: {0} files; root={1}" -f $records.Count,$backup)
    Write-Output 'The complete App, Config, Data, Start.bat, web.config and Nginx include were copied; source paths were not changed.'
    Write-Output ("Manifest: {0}" -f $manifestPath)
}
catch {
    [IO.File]::WriteAllText($failedMarker,("INCOMPLETE - DO NOT USE AS A RESTORE SOURCE`r`n" + $_.Exception.Message),(New-Object Text.UTF8Encoding($false)))
    throw
}
