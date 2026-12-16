param(
    [string]$ReleaseRoot = ''
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$workspaceRoot = (Resolve-Path (Join-Path $repoRoot '..')).Path
$releaseVersion = 'v0.1.15-syntone.6.4'
$releaseName = 'faucet_v0.1.15-syntone.6.4_windows_amd64'
if ([string]::IsNullOrWhiteSpace($ReleaseRoot)) {
    $releaseRoot = Join-Path $workspaceRoot 'Releases\Faucet-v0.1.15-syntone.6.4'
} else {
    $releaseRoot = [IO.Path]::GetFullPath($ReleaseRoot)
}
$stageBase = Join-Path $workspaceRoot 'Releases\.staging'
$stageDir = Join-Path $stageBase ($releaseName + '-' + [Guid]::NewGuid().ToString('N'))
$toolRoot = Join-Path $workspaceRoot 'MCP-Public-Security\Tools'
$goBin = Join-Path $toolRoot 'go1.27.5\go\bin'
$nodeBin = Join-Path $toolRoot 'node-v24.23.0\node-v24.23.0-win-x64'
$npm = Join-Path $nodeBin 'npm.cmd'
$osv = Join-Path $toolRoot 'osv-scanner_windows_amd64.exe'
$exeName = $releaseName + '.exe'
$zipName = $releaseName + '.zip'

if (-not (Test-Path -LiteralPath $releaseRoot)) { New-Item -ItemType Directory -Path $releaseRoot | Out-Null }
if (-not (Test-Path -LiteralPath $stageBase)) { New-Item -ItemType Directory -Path $stageBase | Out-Null }
foreach ($name in @($exeName, $exeName + '.sha256', $zipName, $zipName + '.sha256')) {
    if (Test-Path -LiteralPath (Join-Path $releaseRoot $name)) { throw "Refusing to overwrite release output: $name" }
}
if (-not (Test-Path -LiteralPath $osv)) { throw "OSV scanner is missing: $osv" }
New-Item -ItemType Directory -Path $stageDir | Out-Null

$env:PATH = $goBin + ';' + $env:PATH
$env:PATH = $nodeBin + ';' + $env:PATH
$env:GOPATH = Join-Path $toolRoot 'gopath'
$env:GOMODCACHE = Join-Path $toolRoot 'gomodcache'
$env:GOCACHE = Join-Path $toolRoot 'gocache'
$env:CGO_ENABLED = '0'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'

try {
    Push-Location $repoRoot
    try {
        Push-Location (Join-Path $repoRoot 'ui')
        try {
            & $npm ci
            if ($LASTEXITCODE -ne 0) { throw "npm ci failed: $LASTEXITCODE" }
            & $npm run build
            if ($LASTEXITCODE -ne 0) { throw "npm run build failed: $LASTEXITCODE" }
        }
        finally { Pop-Location }

        $commit = (& git rev-parse HEAD).Trim()
        & git diff --quiet HEAD --
        if ($LASTEXITCODE -ne 0) { throw 'Build from committed source so the EXE commit ID identifies its exact tracked content.' }
        $untrackedInputs = @(& git ls-files --others --exclude-standard -- cmd internal ui packaging/windows go.mod go.sum)
        if ($untrackedInputs.Count -gt 0) { throw "Untracked build inputs must be committed first: $($untrackedInputs -join ', ')" }
        $built = (Get-Date).ToString('yyyy-MM-ddTHH:mm:sszzz')
        $ldflags = "-s -w -X main.version=$releaseVersion -X main.commit=$commit -X main.date=$built"
        $exePath = Join-Path $stageDir 'faucet.exe'
        & (Join-Path $goBin 'go.exe') build -trimpath -buildvcs=false "-ldflags=$ldflags" -o $exePath ./cmd/faucet
        if ($LASTEXITCODE -ne 0) { throw "Windows amd64 Go build failed: $LASTEXITCODE" }

        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README-syntone64.md') -Destination (Join-Path $stageDir 'README.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'CHANGELOG.md'),(Join-Path $PSScriptRoot 'NOTICE'),(Join-Path $PSScriptRoot 'faucet.yaml.example') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'WINDOWS-DEPLOYMENT-syntone64.md') -Destination (Join-Path $stageDir 'WINDOWS-DEPLOYMENT.md')
        Copy-Item -LiteralPath (Join-Path $repoRoot 'LICENSE'),(Join-Path $PSScriptRoot 'Start.bat'),(Join-Path $PSScriptRoot 'web.config') -Destination $stageDir
        [IO.File]::WriteAllText((Join-Path $stageDir 'git-commit.txt'), "$commit`r`n", [Text.UTF8Encoding]::new($false))

        & $osv scan source -r $repoRoot --format cyclonedx-1-6 --all-packages --output-file (Join-Path $stageDir 'sbom.json') --verbosity error
        if ($LASTEXITCODE -notin @(0,1)) { throw "OSV scan failed: $LASTEXITCODE" }
        $sbomPath = Join-Path $stageDir 'sbom.json'
        if (-not (Test-Path -LiteralPath $sbomPath)) { throw 'OSV Scanner did not create sbom.json.' }
        $bom = Get-Content -LiteralPath $sbomPath -Raw | ConvertFrom-Json -AsHashtable
        if (-not $bom.components.Count) { throw 'Empty SBOM.' }
        $bom.metadata = @{
            timestamp = $built
            component = @{ type = 'application'; name = 'faucet'; version = $releaseVersion; purl = "pkg:generic/faucet@$releaseVersion" }
            properties = @(
                @{ name = 'git.commit'; value = $commit },
                @{ name = 'go.version'; value = 'go1.27.5' },
                @{ name = 'target'; value = 'windows/amd64' }
            )
        }
        [IO.File]::WriteAllText($sbomPath, ($bom | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))

        $checksums = foreach ($file in (Get-ChildItem -LiteralPath $stageDir -File | Sort-Object Name)) {
            $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $file.FullName).Hash.ToLowerInvariant()
            "$hash  $($file.Name)"
        }
        $checksums | Set-Content -Encoding ascii (Join-Path $stageDir 'checksums.txt')

        $versionInfo = (& $exePath version --json | ConvertFrom-Json)
        if ($versionInfo.version -ne $releaseVersion -or $versionInfo.commit -ne $commit -or $versionInfo.os -ne 'windows' -or $versionInfo.arch -ne 'amd64') { throw "Built EXE identity mismatch: $($versionInfo | ConvertTo-Json -Compress)" }
        $zipPath = Join-Path $releaseRoot $zipName
        Compress-Archive -Path (Join-Path $stageDir '*') -DestinationPath $zipPath -CompressionLevel Optimal

        Copy-Item -LiteralPath $exePath -Destination (Join-Path $releaseRoot $exeName)
        Copy-Item -LiteralPath $sbomPath,(Join-Path $stageDir 'git-commit.txt'),(Join-Path $stageDir 'CHANGELOG.md'),(Join-Path $stageDir 'checksums.txt') -Destination $releaseRoot
        $exeHash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $releaseRoot $exeName)).Hash.ToLowerInvariant()
        $zipHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zipPath).Hash.ToLowerInvariant()
        "$exeHash  $exeName" | Set-Content -Encoding ascii (Join-Path $releaseRoot ($exeName + '.sha256'))
        "$zipHash  $zipName" | Set-Content -Encoding ascii (Join-Path $releaseRoot ($zipName + '.sha256'))
        "version=$releaseVersion`ncommit=$commit`nwindows=amd64`nexe_sha256=$exeHash`nzip_sha256=$zipHash`nbuilt=$built"
    }
    finally { Pop-Location }
}
finally {
    if (Test-Path -LiteralPath $stageDir) {
        $resolvedStage = (Resolve-Path -LiteralPath $stageDir).Path
        $resolvedBase = (Resolve-Path -LiteralPath $stageBase).Path
        if (-not $resolvedStage.StartsWith($resolvedBase + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Refusing to remove staging directory outside release staging: $resolvedStage" }
        Remove-Item -LiteralPath $resolvedStage -Recurse -Force
    }
}
