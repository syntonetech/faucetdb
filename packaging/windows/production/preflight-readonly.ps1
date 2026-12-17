[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$AppRoot,
    [Parameter(Mandatory = $true)][string]$ConfigRoot,
    [Parameter(Mandatory = $true)][string]$ConfigFile,
    [Parameter(Mandatory = $true)][string]$DataRoot,
    [Parameter(Mandatory = $true)][string]$StartBatPath,
    [Parameter(Mandatory = $true)][string]$WebConfigPath,
    [Parameter(Mandatory = $true)][string]$NginxConfigPath,
    [Parameter(Mandatory = $true)][string]$Sqlite3Exe,
    [Parameter(Mandatory = $true)][string]$CandidateRoot,
    [Parameter(Mandatory = $true)][string]$ExpectedCommit,
    [Parameter(Mandatory = $true)][string]$ExpectedExeSha256,
    [Parameter(Mandatory = $true)][string]$ExpectedZipSha256,
    [string]$SnapshotPath = ''
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$baselineCommit = 'f572d6569d4fda8699f6211b175862a807893c42'
$baselineExeHash = 'df68cc2890aa7f43cd55c06f1ed122f4273d9223cc26756cdec57c1e5c76b20a'

function Get-FullPath([string]$Path) { [IO.Path]::GetFullPath($Path) }
function Assert-Path([string]$Path, [string]$Kind) {
    if (-not (Test-Path -LiteralPath $Path -PathType $Kind)) { throw "Required $Kind is missing: $Path" }
}
function Get-Sha256([string]$Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant() }
function Get-FileSidecarHash([string]$Path) {
    Assert-Path ($Path + '.sha256') Leaf
    $value = ((Get-Content -LiteralPath ($Path + '.sha256') -Raw).Trim() -split '\s+')[0]
    if ($value -notmatch '^[0-9a-fA-F]{64}$') { throw "Invalid SHA-256 sidecar: $Path.sha256" }
    return $value.ToLowerInvariant()
}
function Invoke-Sqlite([string]$Sql) {
    $lines = @(& $Sqlite3Exe -readonly -batch -noheader $dbPath $Sql 2>&1)
    $code = $LASTEXITCODE
    if ($code -ne 0) { throw "Read-only SQLite query failed (exit $code): $($lines -join ' ')" }
    return $lines
}
function Get-SqlScalar([string]$Sql) {
    $lines = @(Invoke-Sqlite $Sql)
    if ($lines.Count -ne 1) { throw "Expected one SQLite result row; received $($lines.Count)." }
    return [string]$lines[0]
}
function Get-ContentFingerprint([string]$Sql) {
    $lines = @(Invoke-Sqlite $Sql | ForEach-Object { [string]$_ })
    $payload = [string]::Join("`n", $lines)
    $bytes = [Text.Encoding]::UTF8.GetBytes($payload)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($sha.ComputeHash($bytes))).Replace('-', '').ToLowerInvariant() }
    finally { $sha.Dispose() }
}
function Assert-NotNested([string]$Path, [string[]]$ProtectedPaths) {
    $candidate = (Get-FullPath $Path).TrimEnd('\') + '\'
    foreach ($protected in $ProtectedPaths) {
        $item = (Get-FullPath $protected).TrimEnd('\') + '\'
        if ($candidate.StartsWith($item, [StringComparison]::OrdinalIgnoreCase) -or
            $item.StartsWith($candidate, [StringComparison]::OrdinalIgnoreCase)) {
            throw "SnapshotPath must be separate from App/Config/Data: $Path"
        }
    }
}

foreach ($path in @($AppRoot, $ConfigRoot, $DataRoot, $CandidateRoot)) { Assert-Path $path Container }
foreach ($path in @($ConfigFile, $StartBatPath, $WebConfigPath, $NginxConfigPath, $Sqlite3Exe)) { Assert-Path $path Leaf }
if ($ExpectedCommit -notmatch '^[0-9a-fA-F]{40}$' -or $ExpectedExeSha256 -notmatch '^[0-9a-fA-F]{64}$' -or $ExpectedZipSha256 -notmatch '^[0-9a-fA-F]{64}$') {
    throw 'ExpectedCommit and both expected SHA-256 values must be copied from the approved RC2 release manifest.'
}

$exePath = Join-Path $AppRoot 'faucet.exe'
$dbPath = Join-Path $DataRoot 'faucet.db'
Assert-Path $exePath Leaf
Assert-Path $dbPath Leaf
if ((Get-Sha256 $exePath) -ne $baselineExeHash) { throw 'Running app directory does not contain the published .6.4 executable hash.' }

$candidateExe = Join-Path $CandidateRoot 'faucet_v0.1.15-syntone.6.5-rc2_windows_amd64.exe'
$candidateZip = Join-Path $CandidateRoot 'faucet_v0.1.15-syntone.6.5-rc2_windows_amd64.zip'
Assert-Path $candidateExe Leaf
Assert-Path $candidateZip Leaf
$candidateBuild = Get-Content -LiteralPath (Join-Path $CandidateRoot 'build-record.json') -Raw | ConvertFrom-Json
$candidateCommit = (Get-Content -LiteralPath (Join-Path $CandidateRoot 'git-commit.txt') -Raw).Trim()
if ($candidateBuild.version -ne 'v0.1.15-syntone.6.5-rc2' -or $candidateBuild.git_commit -ne $ExpectedCommit -or $candidateCommit -ne $ExpectedCommit) {
    throw 'RC2 version or Commit does not match the approved deployment inputs.'
}
$candidateExeHash = Get-Sha256 $candidateExe
$candidateZipHash = Get-Sha256 $candidateZip
if ($candidateExeHash -ne $ExpectedExeSha256.ToLowerInvariant() -or (Get-FileSidecarHash $candidateExe) -ne $candidateExeHash) { throw 'RC2 executable hash mismatch.' }
if ($candidateZipHash -ne $ExpectedZipSha256.ToLowerInvariant() -or (Get-FileSidecarHash $candidateZip) -ne $candidateZipHash) { throw 'RC2 ZIP hash mismatch.' }

$startText = Get-Content -LiteralPath $StartBatPath -Raw
foreach ($required in @($exePath, $DataRoot, $ConfigFile)) {
    if ($startText.IndexOf($required, [StringComparison]::OrdinalIgnoreCase) -lt 0) { throw "Start.bat does not reference the confirmed production path: $required" }
}
$webXml = New-Object System.Xml.XmlDocument
$webXml.XmlResolver = $null
$webXml.Load((Get-FullPath $WebConfigPath))
$platform = $webXml.SelectSingleNode('/configuration/system.webServer/httpPlatform')
if ($null -eq $platform -or $platform.arguments -notmatch 'Start\.bat') { throw 'web.config does not contain the reviewed HttpPlatformHandler Start.bat entry.' }
$nginxText = Get-Content -LiteralPath $NginxConfigPath -Raw
if ($nginxText -match 'your-iis-host\.example|faucet\.example\.com') {
    throw 'Nginx configuration still contains a sample placeholder; review it against the live site before proceeding.'
}

$processes = @(Get-CimInstance Win32_Process -Filter "Name='faucet.exe'" -ErrorAction Stop)
$appPrefix = (Get-FullPath $AppRoot).TrimEnd('\') + '\'
$matching = @($processes | Where-Object {
    if ([string]::IsNullOrWhiteSpace([string]$_.ExecutablePath)) { throw 'Cannot identify every faucet.exe process path; run preflight elevated and retry.' }
    ([string]$_.ExecutablePath).StartsWith($appPrefix, [StringComparison]::OrdinalIgnoreCase)
})
if ($matching.Count -ne 1) { throw "Expected one .6.4 Faucet process under AppRoot; found $($matching.Count). Confirm IIS process state and AppRoot manually." }

$quickCheck = (Get-SqlScalar 'PRAGMA quick_check;').Trim()
if ($quickCheck -ne 'ok') { throw "SQLite PRAGMA quick_check failed: $quickCheck" }
$readAllRoleCount = [int](Get-SqlScalar "SELECT COUNT(*) FROM roles WHERE name='ReadALL';")
$readAllRuleCount = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND ra.service_name='SuposMain' AND ra.component IN ('_knowledge','_knowledge/*') AND ra.verb_mask=1 AND ra.requestor_mask=1;")
if ($readAllRoleCount -ne 1) { throw "Expected exactly one saved ReadALL role; found $readAllRoleCount." }
if ($readAllRuleCount -gt 2) { throw "ReadALL already has duplicate SuposMain knowledge GET rules ($readAllRuleCount); review them before change." }
$readAllWriteRuleCount = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND (ra.service_name IN ('SuposMain','*') OR (substr(ra.service_name,-1)='*' AND substr('SuposMain',1,length(ra.service_name)-1)=substr(ra.service_name,1,length(ra.service_name)-1))) AND (ra.component='*' OR substr(ra.component,1,10)='_knowledge') AND (ra.verb_mask & 30)<>0;")
if ($readAllWriteRuleCount -ne 0) { throw "ReadALL has $readAllWriteRuleCount broad/knowledge write permission rule(s) that must be reviewed before adding knowledge reads." }
$snapshot = [ordered]@{
    format = 'faucet-production-preflight'
    snapshot_version = '1.0.0'
    captured_utc = [DateTimeOffset]::UtcNow.ToString('o')
    baseline_version = 'v0.1.15-syntone.6.4'
    baseline_commit = $baselineCommit
    database_quick_check = $quickCheck
    services_fingerprint = Get-ContentFingerprint "SELECT id||'|'||name||'|'||label||'|'||description||'|'||driver||'|'||schema_name||'|'||read_only||'|'||raw_sql_allowed||'|'||is_active||'|'||schema_lock||'|'||max_open_conns||'|'||max_idle_conns||'|'||conn_max_lifetime_ms||'|'||conn_max_idle_time_ms||'|'||connect_timeout_ms||'|'||default_query_timeout_ms||'|'||max_query_timeout_ms||'|'||pool_config_version FROM services ORDER BY id;"
    roles_fingerprint = Get-ContentFingerprint "SELECT id||'|'||name||'|'||COALESCE(description,'')||'|'||is_active FROM roles ORDER BY id;"
    api_keys_fingerprint = Get-ContentFingerprint "SELECT id||'|'||role_id||'|'||is_active||'|'||COALESCE(expires_at,'') FROM api_keys ORDER BY id;"
    permission_fingerprint = Get-ContentFingerprint "SELECT r.id||'|'||ra.service_name||'|'||ra.component||'|'||ra.verb_mask||'|'||ra.requestor_mask||'|'||ra.filters_json||'|'||ra.filter_op FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE NOT (r.name='ReadALL' AND ra.service_name='SuposMain' AND ra.component IN ('_knowledge','_knowledge/*') AND ra.verb_mask=1 AND ra.requestor_mask=1) ORDER BY r.id,ra.service_name,ra.component,ra.verb_mask,ra.requestor_mask,ra.filters_json,ra.filter_op;"
    service_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM services;')
    role_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM roles;')
    api_key_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM api_keys;')
    key_status_groups = @(Invoke-Sqlite "SELECT is_active||'|'||CASE WHEN expires_at IS NULL THEN 'no_expiry' ELSE 'has_expiry' END||'|'||COUNT(*) FROM api_keys GROUP BY is_active,(expires_at IS NULL) ORDER BY 1;")
    role_access_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM role_access;')
    readall_role_count = $readAllRoleCount
    readall_suposmain_exact_get_rule_count = $readAllRuleCount
    readall_other_service_knowledge_rule_count = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND ra.service_name<>'SuposMain' AND substr(ra.component,1,10)='_knowledge';")
    readall_suposmain_knowledge_write_rule_count = $readAllWriteRuleCount
    knowledge_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM business_knowledge;')
    knowledge_groups = @(Invoke-Sqlite "SELECT kind||'|'||review_status||'|'||state||'|'||COUNT(*) FROM business_knowledge GROUP BY kind,review_status,state ORDER BY kind,review_status,state;")
    knowledge_fingerprint = (Get-ContentFingerprint "SELECT id||'|'||service_id||'|'||natural_key||'|'||kind||'|'||locale||'|'||sensitivity||'|'||review_status||'|'||COALESCE(reviewer_admin_id,'')||'|'||COALESCE(reviewed_at,'')||'|'||state||'|'||exposure||'|'||COALESCE(valid_from,'')||'|'||COALESCE(valid_to,'')||'|'||schema_fingerprint||'|'||revision||'|'||content_sha256||'|'||duplicate_sha256 FROM business_knowledge ORDER BY id;") + ':' + (Get-ContentFingerprint "SELECT knowledge_id||'|'||ordinal||'|'||schema_name||'|'||object_type||'|'||object_name||'|'||column_name||'|'||target_role||'|'||fingerprint FROM business_knowledge_targets ORDER BY knowledge_id,ordinal;")
}
Write-Output (".6.4 binary hash and SQLite baseline verified; services={0}, roles={1}, API keys={2}, knowledge={3}, ReadALL/SuposMain exact GET rules={4}/2" -f $snapshot.service_count,$snapshot.role_count,$snapshot.api_key_count,$snapshot.knowledge_count,$snapshot.readall_suposmain_exact_get_rule_count)
Write-Output ("Candidate verified; version={0}, Commit={1}, EXE SHA-256={2}, ZIP SHA-256={3}" -f $candidateBuild.version,$ExpectedCommit,$candidateExeHash,$candidateZipHash)
Write-Output 'No service, application file, Config, Data, permission or network state was changed by this script.'

if (-not [string]::IsNullOrWhiteSpace($SnapshotPath)) {
    Assert-NotNested $SnapshotPath @($AppRoot,$ConfigRoot,$DataRoot)
    $snapshotFullPath = Get-FullPath $SnapshotPath
    $snapshotParent = Split-Path -Parent $snapshotFullPath
    Assert-Path $snapshotParent Container
    if (Test-Path -LiteralPath $snapshotFullPath) { throw "SnapshotPath already exists; refusing to overwrite: $snapshotFullPath" }
    $json = $snapshot | ConvertTo-Json -Depth 8
    [IO.File]::WriteAllText($snapshotFullPath,$json,(New-Object Text.UTF8Encoding($false)))
    Write-Output "Preflight comparison snapshot written: $snapshotFullPath"
}
