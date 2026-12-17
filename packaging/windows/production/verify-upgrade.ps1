[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$AppRoot,
    [Parameter(Mandatory = $true)][string]$DataRoot,
    [Parameter(Mandatory = $true)][string]$Sqlite3Exe,
    [Parameter(Mandatory = $true)][string]$CandidateRoot,
    [Parameter(Mandatory = $true)][string]$CandidateZipPath,
    [Parameter(Mandatory = $true)][string]$BaselineSnapshot,
    [Parameter(Mandatory = $true)][string]$ExpectedCommit,
    [Parameter(Mandatory = $true)][string]$ExpectedExeSha256,
    [Parameter(Mandatory = $true)][string]$ExpectedZipSha256,
    [Parameter(Mandatory = $true)][string]$HealthBaseUrl
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ExpectedVersion = 'v0.1.15-syntone.6.5-rc2'

function Assert-Path([string]$Path, [string]$Kind) {
    if (-not (Test-Path -LiteralPath $Path -PathType $Kind)) { throw "Required $Kind is missing: $Path" }
}
function Get-Sha256([string]$Path) { (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant() }
function Get-SidecarHash([string]$Path) {
    Assert-Path ($Path + '.sha256') Leaf
    $value = ((Get-Content -LiteralPath ($Path + '.sha256') -Raw).Trim() -split '\s+')[0]
    if ($value -notmatch '^[0-9a-fA-F]{64}$') { throw "Invalid SHA-256 sidecar for: $Path" }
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
    $payload = [string]::Join("`n",$lines)
    $bytes = [Text.Encoding]::UTF8.GetBytes($payload)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return ([BitConverter]::ToString($sha.ComputeHash($bytes))).Replace('-','').ToLowerInvariant() }
    finally { $sha.Dispose() }
}
function Assert-Same([string]$Label, $Before, $After) {
    if ([string]$Before -cne [string]$After) { throw "$Label changed from the .6.4 baseline." }
}
function Assert-Http200([string]$Uri) {
    try {
        $response = Invoke-WebRequest -UseBasicParsing -Method Get -Uri $Uri -TimeoutSec 10
        if ([int]$response.StatusCode -ne 200) { throw "$Uri returned HTTP $($response.StatusCode)." }
    } catch {
        if ($_.Exception.Response -and $_.Exception.Response.StatusCode) {
            throw "$Uri returned HTTP $([int]$_.Exception.Response.StatusCode)."
        }
        throw "Could not verify ${Uri}: $($_.Exception.Message)"
    }
}

foreach ($path in @($AppRoot,$DataRoot,$CandidateRoot)) { Assert-Path $path Container }
foreach ($path in @($Sqlite3Exe,$CandidateZipPath,$BaselineSnapshot)) { Assert-Path $path Leaf }
foreach ($value in @($ExpectedCommit)) { if ($value -notmatch '^[0-9a-fA-F]{40}$') { throw 'ExpectedCommit must be a full Git Commit from the approved manifest.' } }
foreach ($value in @($ExpectedExeSha256,$ExpectedZipSha256)) { if ($value -notmatch '^[0-9a-fA-F]{64}$') { throw 'Expected SHA-256 values must be copied from the approved manifest.' } }
$baseline = Get-Content -LiteralPath $BaselineSnapshot -Raw | ConvertFrom-Json
if ($baseline.format -ne 'faucet-production-preflight' -or $baseline.snapshot_version -ne '1.0.0' -or $baseline.baseline_commit -ne 'f572d6569d4fda8699f6211b175862a807893c42') {
    throw 'BaselineSnapshot is not a supported `.6.4` preflight snapshot.'
}

$exePath = Join-Path $AppRoot 'faucet.exe'
$dbPath = Join-Path $DataRoot 'faucet.db'
$candidateExe = Join-Path $CandidateRoot 'faucet_v0.1.15-syntone.6.5-rc2_windows_amd64.exe'
Assert-Path $exePath Leaf
Assert-Path $dbPath Leaf
Assert-Path $candidateExe Leaf
$record = Get-Content -LiteralPath (Join-Path $CandidateRoot 'build-record.json') -Raw | ConvertFrom-Json
$packageCommit = (Get-Content -LiteralPath (Join-Path $CandidateRoot 'git-commit.txt') -Raw).Trim()
if ($record.version -ne $ExpectedVersion -or $record.git_commit -ne $ExpectedCommit -or $packageCommit -ne $ExpectedCommit) { throw 'Candidate build record or Commit mismatch.' }
$candidateHash = Get-Sha256 $candidateExe
$zipHash = Get-Sha256 $CandidateZipPath
if ($candidateHash -ne $ExpectedExeSha256.ToLowerInvariant() -or (Get-SidecarHash $candidateExe) -ne $candidateHash) { throw 'Candidate EXE SHA-256 mismatch.' }
if ($zipHash -ne $ExpectedZipSha256.ToLowerInvariant() -or (Get-SidecarHash $CandidateZipPath) -ne $zipHash) { throw 'Candidate ZIP SHA-256 mismatch.' }
if ((Get-Sha256 $exePath) -ne $candidateHash) { throw 'Installed faucet.exe differs from the verified candidate executable.' }

$safeConfig = Join-Path $CandidateRoot 'faucet.yaml.example'
Assert-Path $safeConfig Leaf
$identityLines = @(& $exePath --config $safeConfig version --json 2>&1)
if ($LASTEXITCODE -ne 0) { throw 'Installed faucet.exe version command failed.' }
try { $identity = ($identityLines -join "`n") | ConvertFrom-Json } catch { throw 'Installed executable did not return valid version JSON.' }
if ($identity.version -ne $ExpectedVersion -or $identity.commit -ne $ExpectedCommit -or $identity.os -ne 'windows' -or $identity.arch -ne 'amd64') { throw 'Installed executable identity differs from the approved Windows x64 candidate.' }

$healthRoot = $HealthBaseUrl.TrimEnd('/')
Assert-Http200 ($healthRoot + '/healthz')
Assert-Http200 ($healthRoot + '/readyz')
$quickCheck = (Get-SqlScalar 'PRAGMA quick_check;').Trim()
if ($quickCheck -ne 'ok') { throw "SQLite quick_check failed: $quickCheck" }
$auditTableCount = [int](Get-SqlScalar "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='system_deletion_audit';")
$auditIndexCount = [int](Get-SqlScalar "SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_system_deletion_audit_created';")
if ($auditTableCount -ne 1 -or $auditIndexCount -ne 1) { throw 'SQLite v10 audit table or index is missing.' }

$after = [ordered]@{
    services_fingerprint = Get-ContentFingerprint "SELECT id||'|'||name||'|'||label||'|'||description||'|'||driver||'|'||schema_name||'|'||read_only||'|'||raw_sql_allowed||'|'||is_active||'|'||schema_lock||'|'||max_open_conns||'|'||max_idle_conns||'|'||conn_max_lifetime_ms||'|'||conn_max_idle_time_ms||'|'||connect_timeout_ms||'|'||default_query_timeout_ms||'|'||max_query_timeout_ms||'|'||pool_config_version FROM services ORDER BY id;"
    roles_fingerprint = Get-ContentFingerprint "SELECT id||'|'||name||'|'||COALESCE(description,'')||'|'||is_active FROM roles ORDER BY id;"
    api_keys_fingerprint = Get-ContentFingerprint "SELECT id||'|'||role_id||'|'||is_active||'|'||COALESCE(expires_at,'') FROM api_keys ORDER BY id;"
    permission_fingerprint = Get-ContentFingerprint "SELECT r.id||'|'||ra.service_name||'|'||ra.component||'|'||ra.verb_mask||'|'||ra.requestor_mask||'|'||ra.filters_json||'|'||ra.filter_op FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE NOT (r.name='ReadALL' AND ra.service_name='SuposMain' AND ra.component IN ('_knowledge','_knowledge/*') AND ra.verb_mask=1 AND ra.requestor_mask=1) ORDER BY r.id,ra.service_name,ra.component,ra.verb_mask,ra.requestor_mask,ra.filters_json,ra.filter_op;"
    service_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM services;')
    role_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM roles;')
    api_key_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM api_keys;')
    role_access_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM role_access;')
    key_status_groups = @(Invoke-Sqlite "SELECT is_active||'|'||CASE WHEN expires_at IS NULL THEN 'no_expiry' ELSE 'has_expiry' END||'|'||COUNT(*) FROM api_keys GROUP BY is_active,(expires_at IS NULL) ORDER BY 1;")
    readall_rule_rows = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND ra.service_name='SuposMain' AND ra.component IN ('_knowledge','_knowledge/*') AND ra.verb_mask=1 AND ra.requestor_mask=1;")
    readall_other_service_knowledge_rule_count = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND ra.service_name<>'SuposMain' AND substr(ra.component,1,10)='_knowledge';")
    readall_suposmain_knowledge_write_rule_count = [int](Get-SqlScalar "SELECT COUNT(*) FROM role_access ra JOIN roles r ON r.id=ra.role_id WHERE r.name='ReadALL' AND (ra.service_name IN ('SuposMain','*') OR (substr(ra.service_name,-1)='*' AND substr('SuposMain',1,length(ra.service_name)-1)=substr(ra.service_name,1,length(ra.service_name)-1))) AND (ra.component='*' OR substr(ra.component,1,10)='_knowledge') AND (ra.verb_mask & 30)<>0;")
    knowledge_count = [int](Get-SqlScalar 'SELECT COUNT(*) FROM business_knowledge;')
    knowledge_groups = @(Invoke-Sqlite "SELECT kind||'|'||review_status||'|'||state||'|'||COUNT(*) FROM business_knowledge GROUP BY kind,review_status,state ORDER BY kind,review_status,state;")
    knowledge_fingerprint = (Get-ContentFingerprint "SELECT id||'|'||service_id||'|'||natural_key||'|'||kind||'|'||locale||'|'||sensitivity||'|'||review_status||'|'||COALESCE(reviewer_admin_id,'')||'|'||COALESCE(reviewed_at,'')||'|'||state||'|'||exposure||'|'||COALESCE(valid_from,'')||'|'||COALESCE(valid_to,'')||'|'||schema_fingerprint||'|'||revision||'|'||content_sha256||'|'||duplicate_sha256 FROM business_knowledge ORDER BY id;") + ':' + (Get-ContentFingerprint "SELECT knowledge_id||'|'||ordinal||'|'||schema_name||'|'||object_type||'|'||object_name||'|'||column_name||'|'||target_role||'|'||fingerprint FROM business_knowledge_targets ORDER BY knowledge_id,ordinal;")
}

foreach ($field in @('services_fingerprint','roles_fingerprint','api_keys_fingerprint','permission_fingerprint','knowledge_fingerprint')) { Assert-Same $field $baseline.$field $after[$field] }
foreach ($field in @('service_count','role_count','api_key_count','knowledge_count')) { Assert-Same $field $baseline.$field $after[$field] }
Assert-Same 'API key active/revoked and expiry-presence groups' ([string]::Join("`n",@($baseline.key_status_groups))) ([string]::Join("`n",@($after.key_status_groups)))
Assert-Same 'business knowledge kind/review/state groups' ([string]::Join("`n",@($baseline.knowledge_groups))) ([string]::Join("`n",@($after.knowledge_groups)))
$newGrantRows = [Math]::Max(0,2-[int]$baseline.readall_suposmain_exact_get_rule_count)
Assert-Same 'role access rows outside the two ReadALL rules' ([int]$baseline.role_access_count+$newGrantRows) $after.role_access_count
if ($after.readall_rule_rows -ne 2) { throw "ReadALL/SuposMain must have exactly two GET-only knowledge rules; found $($after.readall_rule_rows)." }
Assert-Same 'ReadALL knowledge write-rule count' $baseline.readall_suposmain_knowledge_write_rule_count $after.readall_suposmain_knowledge_write_rule_count
Assert-Same 'ReadALL other-service knowledge-rule count' $baseline.readall_other_service_knowledge_rule_count $after.readall_other_service_knowledge_rule_count

Write-Output ("Upgrade checks passed: version={0}; Commit={1}; EXE SHA-256={2}" -f $identity.version,$identity.commit,$candidateHash)
Write-Output ("SQLite quick_check=ok; services={0}; roles={1}; API keys={2}; knowledge={3}; ReadALL/SuposMain GET rules=2; v10 audit table/index=present" -f $after.service_count,$after.role_count,$after.api_key_count,$after.knowledge_count)
Write-Output 'No raw API key, API key hash, DSN, YAML content, or business knowledge payload was read or printed.'
Write-Output 'Authenticated REST/MCP and UI role editing remain operator checks; use the separate runbook steps without recording secrets or business rows.'
