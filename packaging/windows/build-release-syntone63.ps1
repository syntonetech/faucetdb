$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$workspaceRoot = (Resolve-Path (Join-Path $repoRoot '..')).Path
$releaseVersion = 'v0.1.15-syntone.6.3'
$releaseName = 'faucet_v0.1.15-syntone.6.3_windows_amd64'
$releaseRoot = Join-Path $workspaceRoot 'Development\Release-Syntone63\candidate'
if (-not (Test-Path -LiteralPath $releaseRoot)) {New-Item -Type Directory -Path $releaseRoot | Out-Null}
$releaseZip = Join-Path $releaseRoot ($releaseName + '.zip')
$releaseHashFile = $releaseZip + '.sha256'
$stageBase = Join-Path $workspaceRoot 'Development\Release-Syntone63\release-staging'
$stageDir = Join-Path $stageBase ($releaseName + '-' + [Guid]::NewGuid().ToString('N'))
$toolRoot = Join-Path $workspaceRoot 'MCP-Public-Security\Tools'
$goBin = Join-Path $toolRoot 'go1.27.5\go\bin'
$nodeBin = Join-Path $toolRoot 'node-v24.23.0\node-v24.23.0-win-x64'
$npm = Join-Path $nodeBin 'npm.cmd'
$osv = Join-Path $toolRoot 'osv-scanner_windows_amd64.exe'

if (-not (Test-Path -LiteralPath $releaseRoot)) { New-Item -ItemType Directory -Path $releaseRoot | Out-Null }
if (-not (Test-Path -LiteralPath $stageBase)) { New-Item -ItemType Directory -Path $stageBase | Out-Null }
if (Test-Path -LiteralPath $releaseZip) { throw "Refusing to overwrite existing release archive: $releaseZip" }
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
        $commitShort = $commit
        $built = (Get-Date).ToString('yyyy-MM-ddTHH:mm:sszzz')
        $ldflags = "-s -w -X main.version=$releaseVersion -X main.commit=$commitShort -X main.date=$built"
        & (Join-Path $goBin 'go.exe') build -trimpath -buildvcs=false "-ldflags=$ldflags" -o (Join-Path $stageDir 'faucet.exe') ./cmd/faucet
        if ($LASTEXITCODE -ne 0) { throw "Windows amd64 Go build failed: $LASTEXITCODE" }

        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README-syntone63.md') -Destination (Join-Path $stageDir 'README.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'CHANGELOG.md'),(Join-Path $PSScriptRoot 'NOTICE'),(Join-Path $PSScriptRoot 'Start.bat'),(Join-Path $PSScriptRoot 'web.config'),(Join-Path $PSScriptRoot 'faucet.yaml.example') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'WINDOWS-DEPLOYMENT-syntone63.md') -Destination (Join-Path $stageDir 'WINDOWS-DEPLOYMENT.md')
        Copy-Item -LiteralPath (Join-Path $repoRoot 'LICENSE') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'nginx-service63.conf') -Destination (Join-Path $stageDir 'nginx-location.conf')

        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Faucet-Service.ps1'),(Join-Path $PSScriptRoot 'WinSW.template.xml') -Destination $stageDir
        & $osv scan source -r $repoRoot --format cyclonedx-1-6 --all-packages --output-file (Join-Path $stageDir 'sbom.json') --verbosity error
        if ($LASTEXITCODE -notin @(0,1)) { throw "OSV scan failed: $LASTEXITCODE" }
        if (-not (Test-Path -LiteralPath (Join-Path $stageDir 'sbom.json'))) { throw 'OSV Scanner did not create sbom.json.' }

        $sbomPath = Join-Path $stageDir 'sbom.json'
        $bom = Get-Content -LiteralPath $sbomPath -Raw | ConvertFrom-Json -AsHashtable
        if (-not $bom.components.Count) { throw "Empty SBOM" }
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

        Compress-Archive -Path (Join-Path $stageDir '*') -DestinationPath $releaseZip -CompressionLevel Optimal -Update
        $zipHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $releaseZip).Hash.ToLowerInvariant()
        "$zipHash  $([IO.Path]::GetFileName($releaseZip))" | Set-Content -Encoding ascii $releaseHashFile

        $versionInfo = (& (Join-Path $stageDir 'faucet.exe') version --json | ConvertFrom-Json)
        if ($versionInfo.version -ne $releaseVersion -or $versionInfo.commit -ne $commitShort -or $versionInfo.os -ne 'windows' -or $versionInfo.arch -ne 'amd64') { throw "Built EXE identity mismatch: $($versionInfo | ConvertTo-Json -Compress)" }
        Get-Content -LiteralPath (Join-Path $stageDir 'checksums.txt')
        "release_zip=$releaseZip sha256=$zipHash commit=$commit built=$built"
    }
    finally { Pop-Location }
}
finally {
    if (Test-Path -LiteralPath $stageDir) {
        $resolvedStage = (Resolve-Path -LiteralPath $stageDir).Path
        $resolvedBase = (Resolve-Path -LiteralPath $stageBase).Path
        if (-not $resolvedStage.StartsWith($resolvedBase + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Refusing to remove staging directory outside release-staging: $resolvedStage" }
        Remove-Item -LiteralPath $resolvedStage -Recurse -Force
    }
}
