[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$BackupRoot,
    [Parameter(Mandatory = $true)][string]$ForensicRoot,
    [Parameter(Mandatory = $true)][string]$AppRoot,
    [Parameter(Mandatory = $true)][string]$ConfigRoot,
    [Parameter(Mandatory = $true)][string]$DataRoot,
    [Parameter(Mandatory = $true)][string]$StartBatPath,
    [Parameter(Mandatory = $true)][string]$WebConfigPath,
    [Parameter(Mandatory = $true)][string]$NginxConfigPath,
    [switch]$ConfirmServiceStopped,
    [switch]$ConfirmMaintenanceWindow,
    [switch]$ConfirmRestorePreUpgradeData
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
if (-not $ConfirmServiceStopped -or -not $ConfirmMaintenanceWindow -or -not $ConfirmRestorePreUpgradeData) {
    throw 'Rollback requires -ConfirmServiceStopped -ConfirmMaintenanceWindow -ConfirmRestorePreUpgradeData after human review.'
}

function Get-FullPath([string]$Path) { [IO.Path]::GetFullPath($Path) }
function Assert-Path([string]$Path, [string]$Kind) {
    if (-not (Test-Path -LiteralPath $Path -PathType $Kind)) { throw "Required $Kind is missing: $Path" }
}
function Test-PathOverlap([string]$Left, [string]$Right) {
    $a = (Get-FullPath $Left).TrimEnd('\') + '\'
    $b = (Get-FullPath $Right).TrimEnd('\') + '\'
    return $a.StartsWith($b,[StringComparison]::OrdinalIgnoreCase) -or $b.StartsWith($a,[StringComparison]::OrdinalIgnoreCase)
}
function Copy-DirectoryContents([string]$Source, [string]$Destination) {
    New-Item -ItemType Directory -Path $Destination | Out-Null
    foreach ($item in @(Get-ChildItem -LiteralPath $Source -Force -ErrorAction Stop)) {
        Copy-Item -LiteralPath $item.FullName -Destination $Destination -Recurse -Force -ErrorAction Stop
    }
}
function Get-TreeRecords([string]$Root) {
    $records = @()
    foreach ($file in @(Get-ChildItem -LiteralPath $Root -File -Force -Recurse -ErrorAction Stop | Sort-Object FullName)) {
        $relative = $file.FullName.Substring($Root.Length).TrimStart([char[]]@('\','/')).Replace('\','/')
        $records += [pscustomobject]@{ path=$relative; bytes=[int64]$file.Length; sha256=(Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash.ToLowerInvariant() }
    }
    return $records
}
function Assert-TreeEqualsBackup([string]$SourceRoot, [string]$BackupPrefix, $ManifestEntries) {
    $expected = @($ManifestEntries | Where-Object { ([string]$_.path).StartsWith($BackupPrefix + '/',[StringComparison]::OrdinalIgnoreCase) })
    $actual = @(Get-TreeRecords $SourceRoot)
    if ($actual.Count -ne $expected.Count) { throw "Staged restore file count differs from backup folder $BackupPrefix." }
    $expectedMap = @{}
    foreach ($entry in $expected) { $expectedMap[[string]$entry.path.Substring($BackupPrefix.Length+1)] = $entry }
    foreach ($entry in $actual) {
        if (-not $expectedMap.ContainsKey($entry.path)) { throw "Unexpected staged file under ${BackupPrefix}: $($entry.path)" }
        $sourceEntry = $expectedMap[$entry.path]
        if ($entry.sha256 -ne [string]$sourceEntry.sha256 -or $entry.bytes -ne [int64]$sourceEntry.bytes) { throw "Staged restore hash mismatch: $BackupPrefix/$($entry.path)" }
    }
}
function Assert-FileEqualsBackup([string]$Path, [string]$BackupRelativePath, $ManifestEntries) {
    $entry = @($ManifestEntries | Where-Object { [string]$_.path -ceq $BackupRelativePath })
    if ($entry.Count -ne 1) { throw "Backup manifest must contain exactly one $BackupRelativePath entry." }
    $actualHash = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actualHash -ne [string]$entry[0].sha256 -or (Get-Item -LiteralPath $Path).Length -ne [int64]$entry[0].bytes) { throw "Staged restore file differs from backup: $BackupRelativePath" }
}
function New-UniqueSibling([string]$Path, [string]$Suffix) {
    $candidate = $Path + '.' + $Suffix + '-' + [Guid]::NewGuid().ToString('N')
    if (Test-Path -LiteralPath $candidate) { throw "Refusing to overwrite path: $candidate" }
    return $candidate
}
function Assert-NoOverlaps([string[]]$Paths) {
    for ($i=0; $i -lt $Paths.Count; $i++) {
        for ($j=$i+1; $j -lt $Paths.Count; $j++) {
            if (Test-PathOverlap $Paths[$i] $Paths[$j]) { throw "Restore targets overlap: $($Paths[$i]) and $($Paths[$j])" }
        }
    }
}

Assert-Path $BackupRoot Container
Assert-Path (Join-Path $BackupRoot 'SHA256SUMS.json') Leaf
Assert-Path (Join-Path $BackupRoot 'backup-map.json') Leaf
Assert-Path (Join-Path $BackupRoot 'acl-manifest.json') Leaf
if (Test-Path -LiteralPath $ForensicRoot) { throw "ForensicRoot must be a new, empty path: $ForensicRoot" }
$forensicParent = Split-Path -Parent (Get-FullPath $ForensicRoot)
Assert-Path $forensicParent Container

$targets = @($AppRoot,$ConfigRoot,$DataRoot)
Assert-NoOverlaps $targets
foreach ($path in $targets) { Assert-Path $path Container }
foreach ($path in @($StartBatPath,$WebConfigPath,$NginxConfigPath)) { Assert-Path $path Leaf }
foreach ($path in @($BackupRoot,$ForensicRoot)) {
    foreach ($target in $targets) { if (Test-PathOverlap $path $target) { throw "Backup/ForensicRoot overlaps a restore target: $path" } }
}
if (Test-PathOverlap $BackupRoot $ForensicRoot) { throw 'ForensicRoot and BackupRoot must be separate.' }

$processes = @(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" -ErrorAction Stop)
$appPrefix = (Get-FullPath $AppRoot).TrimEnd('\') + '\'
foreach ($process in $processes) {
    if ([string]::IsNullOrWhiteSpace([string]$process.ExecutablePath)) { throw 'Cannot identify every faucet.exe process. Do not restore until service state is verified.' }
    if (([string]$process.ExecutablePath).StartsWith($appPrefix,[StringComparison]::OrdinalIgnoreCase)) { throw "Faucet is still running from AppRoot (PID $($process.ProcessId))." }
}

$backup = Get-FullPath $BackupRoot
$manifestPath = Join-Path $backup 'SHA256SUMS.json'
$manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
if ($manifest.format -ne 'faucet.backup.sha256-manifest' -or $manifest.manifest_version -ne '1.0.0') { throw 'Unsupported backup manifest.' }
$entries = @($manifest.files)
if ([int]$manifest.file_count -ne $entries.Count) { throw 'Backup manifest file count is invalid.' }
$expectedMap = @{}
foreach ($entry in $entries) {
    $relative = [string]$entry.path
    if ([string]::IsNullOrWhiteSpace($relative) -or $relative.StartsWith('/') -or $relative.Contains(':') -or $relative -match '(^|/)\.\.(/|$)') { throw "Unsafe backup manifest path: $relative" }
    if ($expectedMap.ContainsKey($relative)) { throw "Duplicate backup manifest path: $relative" }
    $expectedMap[$relative] = $entry
}
$actual = @(Get-TreeRecords $backup | Where-Object { $_.path -cne 'SHA256SUMS.json' })
if ($actual.Count -ne $entries.Count) { throw 'Backup has missing or unexpected files compared with its manifest.' }
foreach ($entry in $actual) {
    if (-not $expectedMap.ContainsKey($entry.path) -or $entry.sha256 -ne [string]$expectedMap[$entry.path].sha256 -or $entry.bytes -ne [int64]$expectedMap[$entry.path].bytes) {
        throw "Backup integrity verification failed: $($entry.path)"
    }
}

$map = Get-Content -LiteralPath (Join-Path $backup 'backup-map.json') -Raw | ConvertFrom-Json
if ($map.format -ne 'faucet.production-backup-map' -or $map.map_version -ne '1.0.0' -or $map.baseline -ne 'v0.1.15-syntone.6.4') { throw 'Backup map is not a supported `.6.4` restore map.' }
$aclManifest = Get-Content -LiteralPath (Join-Path $backup 'acl-manifest.json') -Raw | ConvertFrom-Json
if ($aclManifest.format -ne 'faucet.backup.acl-manifest' -or $aclManifest.manifest_version -ne '1.0.0') { throw 'Unsupported backup ACL manifest.' }
foreach ($pair in @(
    @((Get-FullPath $AppRoot),[string]$map.app_root),
    @((Get-FullPath $ConfigRoot),[string]$map.config_root),
    @((Get-FullPath $DataRoot),[string]$map.data_root),
    @((Get-FullPath $StartBatPath),[string]$map.start_bat_path),
    @((Get-FullPath $WebConfigPath),[string]$map.web_config_path),
    @((Get-FullPath $NginxConfigPath),[string]$map.nginx_config_path)
)) { if ($pair[0] -ine $pair[1]) { throw "Restore target differs from backup map: $($pair[0])" } }

$sourceApp = Join-Path $backup 'App'
$sourceConfig = Join-Path $backup 'Config'
$sourceData = Join-Path $backup 'Data'
foreach ($path in @($sourceApp,$sourceConfig,$sourceData)) { Assert-Path $path Container }
$deploy = Join-Path $backup 'Deployment'
$sourceFiles = @(
    [pscustomobject]@{ path=$StartBatPath; backup=(Join-Path $deploy 'Start.bat'); relative='Deployment/Start.bat' },
    [pscustomobject]@{ path=$WebConfigPath; backup=(Join-Path $deploy 'web.config'); relative='Deployment/web.config' },
    [pscustomobject]@{ path=$NginxConfigPath; backup=(Join-Path $deploy 'nginx-faucet.conf'); relative='Deployment/nginx-faucet.conf' }
)
$additionalFiles = @()
foreach ($entry in @($map.additional_deployment_files)) {
    $sourcePath = [string]$entry.source_path
    $relativePath = [string]$entry.backup_relative_path
    if ([string]::IsNullOrWhiteSpace($sourcePath) -or $relativePath -notmatch '^Deployment/Additional/[0-9]{3}-.+') { throw 'Backup map contains an invalid additional deployment-file entry.' }
    $additionalFiles += [pscustomobject]@{ path=$sourcePath; backup=(Join-Path $backup ($relativePath.Replace('/',[IO.Path]::DirectorySeparatorChar))); relative=$relativePath; acl_root=[string]$entry.acl_root }
}
$sourceFiles += $additionalFiles
foreach ($file in $sourceFiles) { Assert-Path $file.backup Leaf }
foreach ($file in $sourceFiles) { Assert-Path (Split-Path -Parent $file.path) Container }
$aclTargets = @{
    App = $AppRoot
    Config = $ConfigRoot
    Data = $DataRoot
    DeploymentStart = $StartBatPath
    DeploymentWebConfig = $WebConfigPath
    DeploymentNginx = $NginxConfigPath
}
foreach ($entry in @($map.additional_deployment_files)) { $aclTargets[[string]$entry.acl_root] = [string]$entry.source_path }
foreach ($record in @($aclManifest.records)) {
    if (-not $aclTargets.ContainsKey([string]$record.root)) { throw "ACL manifest refers to an unknown path group: $($record.root)" }
    $relative = [string]$record.relative_path
    if ($relative.StartsWith('/') -or $relative.Contains(':') -or $relative -match '(^|[\\/])\.\.([\\/]|$)') { throw "Unsafe relative ACL path: $relative" }
    if ([string]::IsNullOrWhiteSpace([string]$record.access_sddl)) { throw "ACL manifest has an empty DACL descriptor for $($record.root)/$relative" }
}

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
New-Item -ItemType Directory -Path $ForensicRoot | Out-Null
$forensicMap = [ordered]@{
    format='faucet.rollback-preservation-map'
    created_utc=[DateTimeOffset]::UtcNow.ToString('o')
    backup_root=$backup
    app_hold=''
    config_hold=''
    data_hold=''
    deployment_holds=@()
}
$stageApp = New-UniqueSibling (Get-FullPath $AppRoot) 'restore-stage'
$stageConfig = New-UniqueSibling (Get-FullPath $ConfigRoot) 'restore-stage'
$stageData = New-UniqueSibling (Get-FullPath $DataRoot) 'restore-stage'
$holdApp = New-UniqueSibling (Get-FullPath $AppRoot) ('post65-' + $stamp)
$holdConfig = New-UniqueSibling (Get-FullPath $ConfigRoot) ('post65-' + $stamp)
$holdData = New-UniqueSibling (Get-FullPath $DataRoot) ('post65-' + $stamp)
$fileOperations = @()
try {
    Copy-DirectoryContents $sourceApp $stageApp
    Copy-DirectoryContents $sourceConfig $stageConfig
    Copy-DirectoryContents $sourceData $stageData
    Assert-TreeEqualsBackup $stageApp 'App' $entries
    Assert-TreeEqualsBackup $stageConfig 'Config' $entries
    Assert-TreeEqualsBackup $stageData 'Data' $entries

    foreach ($file in $sourceFiles) {
        $holdFile = New-UniqueSibling (Get-FullPath $file.path) ('post65-' + $stamp)
        $restoreFilesRoot = Join-Path $ForensicRoot 'Restore-stage'
        if (-not (Test-Path -LiteralPath $restoreFilesRoot)) { New-Item -ItemType Directory -Path $restoreFilesRoot | Out-Null }
        $stageFile = Join-Path $restoreFilesRoot ('{0:D3}-{1}' -f $fileOperations.Count,[IO.Path]::GetFileName($file.path))
        Copy-Item -LiteralPath $file.backup -Destination $stageFile -Force
        Assert-FileEqualsBackup $stageFile $file.relative $entries
        $fileOperations += [pscustomobject]@{ target=(Get-FullPath $file.path); stage=$stageFile; hold=$holdFile; backup_relative=$file.relative }
    }

    $deployForensic = Join-Path $ForensicRoot 'Deployment-current'
    New-Item -ItemType Directory -Path $deployForensic | Out-Null
    for ($forensicIndex=0; $forensicIndex -lt $sourceFiles.Count; $forensicIndex++) {
        $file = $sourceFiles[$forensicIndex]
        $forensicName = ('{0:D3}-{1}' -f $forensicIndex,[IO.Path]::GetFileName($file.path))
        Copy-Item -LiteralPath $file.path -Destination (Join-Path $deployForensic $forensicName) -Force
    }

    Move-Item -LiteralPath $AppRoot -Destination $holdApp
    $forensicMap.app_hold = $holdApp
    Move-Item -LiteralPath $stageApp -Destination $AppRoot
    Move-Item -LiteralPath $ConfigRoot -Destination $holdConfig
    $forensicMap.config_hold = $holdConfig
    Move-Item -LiteralPath $stageConfig -Destination $ConfigRoot
    Move-Item -LiteralPath $DataRoot -Destination $holdData
    $forensicMap.data_hold = $holdData
    Move-Item -LiteralPath $stageData -Destination $DataRoot
    foreach ($operation in $fileOperations) {
        $targetStage = New-UniqueSibling $operation.target 'restore-stage'
        Copy-Item -LiteralPath $operation.stage -Destination $targetStage -Force
        Assert-FileEqualsBackup $targetStage $operation.backup_relative $entries
        Move-Item -LiteralPath $operation.target -Destination $operation.hold
        $forensicMap.deployment_holds += [pscustomobject]@{ target=$operation.target; preserved_as=$operation.hold }
        Move-Item -LiteralPath $targetStage -Destination $operation.target
    }

    foreach ($record in @($aclManifest.records | Sort-Object { if ([string]::IsNullOrWhiteSpace([string]$_.relative_path)) { 0 } else { ([string]$_.relative_path).Split([char[]]@('\','/')).Count } })) {
        if (-not $aclTargets.ContainsKey([string]$record.root)) { throw "ACL manifest refers to an unknown path group: $($record.root)" }
        $targetPath = [string]$aclTargets[[string]$record.root]
        if (-not [string]::IsNullOrWhiteSpace([string]$record.relative_path)) { $targetPath = Join-Path $targetPath ([string]$record.relative_path) }
        $targetKind = 'Leaf'
        if (Test-Path -LiteralPath $targetPath -PathType Container) { $targetKind = 'Container' }
        Assert-Path $targetPath $targetKind
        $targetAcl = Get-Acl -LiteralPath $targetPath -ErrorAction Stop
        $targetAcl.SetSecurityDescriptorSddlForm([string]$record.access_sddl,[Security.AccessControl.AccessControlSections]::Access)
        Set-Acl -LiteralPath $targetPath -AclObject $targetAcl -ErrorAction Stop
    }

    [IO.File]::WriteAllText((Join-Path $ForensicRoot 'rollback-map.json'),($forensicMap | ConvertTo-Json -Depth 8),(New-Object Text.UTF8Encoding($false)))
    Write-Output ("Full .6.4 restore completed from verified backup: {0}" -f $backup)
    Write-Output ("Current post-upgrade App/Config/Data preserved beside their original paths and mapped under: {0}" -f $ForensicRoot)
    Write-Output 'Verify restored .6.4 EXE, Config, SQLite Data, and deployment files before restarting IIS or reopening traffic.'
}
catch {
    $failurePath = Join-Path $ForensicRoot 'ROLLBACK_INCOMPLETE.txt'
    [IO.File]::WriteAllText($failurePath,($_.Exception.ToString() + "`r`nStaging paths: $stageApp ; $stageConfig ; $stageData`r`nPreserved paths: $holdApp ; $holdConfig ; $holdData"),(New-Object Text.UTF8Encoding($false)))
    throw
}
