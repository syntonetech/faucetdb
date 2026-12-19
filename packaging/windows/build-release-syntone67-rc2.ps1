param(
    [string]$ReleaseRoot = ''
)

$ErrorActionPreference = 'Stop'
$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$workspaceRoot = (Resolve-Path (Join-Path $repoRoot '..')).Path
$releaseVersion = 'v0.1.15-syntone.6.7-rc2'
$releaseName = 'faucet_v0.1.15-syntone.6.7-rc2_windows_amd64'
$runtimeSbomName = 'sbom-runtime.cdx.json'
$buildDevSbomName = 'sbom-build-dev.cdx.json'
if ([string]::IsNullOrWhiteSpace($ReleaseRoot)) {
    $releaseRoot = Join-Path $workspaceRoot 'Releases\Faucet-v0.1.15-syntone.6.7-RC2'
} else {
    $releaseRoot = [IO.Path]::GetFullPath($ReleaseRoot)
}
$releaseParent = Split-Path -Parent $releaseRoot
if ([string]::IsNullOrWhiteSpace($releaseParent)) { throw "ReleaseRoot must have a parent directory: $releaseRoot" }
if (-not (Test-Path -LiteralPath $releaseParent)) { New-Item -ItemType Directory -Path $releaseParent | Out-Null }
# Keep staging beside the destination so the final directory move stays on the
# same volume even when a caller supplies a custom ReleaseRoot.
$stageBase = Join-Path $releaseParent '.staging'
$stageDir = Join-Path $stageBase ($releaseName + '-' + [Guid]::NewGuid().ToString('N'))
$releaseStageDir = Join-Path $stageBase ('Faucet-v0.1.15-syntone.6.7-RC2-output-' + [Guid]::NewGuid().ToString('N'))
$buildRoot = Join-Path $stageDir 'source'
$sourceArchive = Join-Path $stageDir 'source.zip'
$toolRoot = Join-Path $workspaceRoot 'MCP-Public-Security\Tools'
$goBin = Join-Path $toolRoot 'go1.27.5\go\bin'
$nodeBin = Join-Path $toolRoot 'node-v24.23.0\node-v24.23.0-win-x64'
$npm = Join-Path $nodeBin 'npm.cmd'
$osv = Join-Path $toolRoot 'osv-scanner_windows_amd64.exe'
$exeName = $releaseName + '.exe'
$zipName = $releaseName + '.zip'

if (Test-Path -LiteralPath $releaseRoot) { throw "Refusing to overwrite an existing release output path: $releaseRoot" }
if (-not (Test-Path -LiteralPath $stageBase)) { New-Item -ItemType Directory -Path $stageBase | Out-Null }
foreach ($name in @($exeName, $exeName + '.sha256', $zipName, $zipName + '.sha256')) {
    if (Test-Path -LiteralPath (Join-Path $releaseRoot $name)) { throw "Refusing to overwrite release output: $name" }
}
if (-not (Test-Path -LiteralPath $osv)) { throw "OSV scanner is missing: $osv" }
New-Item -ItemType Directory -Path $stageDir | Out-Null
New-Item -ItemType Directory -Path $releaseStageDir | Out-Null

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
        $commit = (& git rev-parse HEAD).Trim()
        & git diff --quiet HEAD --
        if ($LASTEXITCODE -ne 0) { throw 'Build from committed source so the EXE commit ID identifies its exact tracked content.' }
        # The temporary UI build regenerates ignored Vite outputs in its clean source snapshot.
        $untrackedInputs = @(& git ls-files --others --exclude-standard -- cmd internal ui packaging/windows go.mod go.sum | Where-Object { $_ -notlike 'internal/ui/dist/assets/*' })
        if ($untrackedInputs.Count -gt 0) { throw "Untracked build inputs must be committed first: $($untrackedInputs -join ', ')" }
        & git archive --format=zip "--output=$sourceArchive" HEAD
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $sourceArchive)) { throw 'Could not export the committed source snapshot.' }
        New-Item -ItemType Directory -Path $buildRoot | Out-Null
        Expand-Archive -LiteralPath $sourceArchive -DestinationPath $buildRoot
        Remove-Item -LiteralPath $sourceArchive -Force

        Push-Location (Join-Path $buildRoot 'ui')
        try {
            & $npm ci
            if ($LASTEXITCODE -ne 0) { throw "npm ci failed: $LASTEXITCODE" }
            & $npm run build
            if ($LASTEXITCODE -ne 0) { throw "npm run build failed: $LASTEXITCODE" }
        }
        finally { Pop-Location }

        $built = (Get-Date).ToString('yyyy-MM-ddTHH:mm:sszzz')
        $ldflags = "-s -w -X main.version=$releaseVersion -X main.commit=$commit -X main.date=$built"
        $exePath = Join-Path $stageDir 'faucet.exe'
        & (Join-Path $goBin 'go.exe') -C $buildRoot build -trimpath -buildvcs=false "-ldflags=$ldflags" -o $exePath ./cmd/faucet
        if ($LASTEXITCODE -ne 0) { throw "Windows amd64 Go build failed: $LASTEXITCODE" }

        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README-syntone67-rc2.md') -Destination (Join-Path $stageDir 'README.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'README-syntone67-rc2-zh-CN.md') -Destination (Join-Path $stageDir 'README.zh-CN.md')
        Copy-Item -LiteralPath (Join-Path $buildRoot 'THIRD-PARTY-NOTICES.md'),(Join-Path $buildRoot 'THIRD-PARTY-LICENSES.csv') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $buildRoot 'licenses') -Destination $stageDir -Recurse
        Copy-Item -LiteralPath (Join-Path $buildRoot 'SECURITY.md') -Destination (Join-Path $stageDir 'SECURITY.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'CHANGELOG-syntone67-rc2.md') -Destination (Join-Path $stageDir 'CHANGELOG.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'NOTICE-syntone67.txt') -Destination (Join-Path $stageDir 'NOTICE')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'faucet.yaml.example') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'WINDOWS-DEPLOYMENT-syntone67.md') -Destination (Join-Path $stageDir 'WINDOWS-DEPLOYMENT.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'UPGRADE-AND-ROLLBACK-syntone67.md') -Destination (Join-Path $stageDir 'UPGRADE-AND-ROLLBACK.md')
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Agent-Knowledge-Maintenance-syntone67.md'),(Join-Path $PSScriptRoot 'Agent-Knowledge-Maintenance.zh-CN.md'),(Join-Path $buildRoot 'internal\knowledge\Faucet-Business-Knowledge-1.0.0.schema.json'),(Join-Path $buildRoot 'internal\knowledge\Faucet-Business-Knowledge-1.0.0.example.json') -Destination $stageDir
        Copy-Item -LiteralPath (Join-Path $buildRoot 'LICENSE'),(Join-Path $PSScriptRoot 'Start.bat'),(Join-Path $PSScriptRoot 'web.config'),(Join-Path $PSScriptRoot 'nginx-faucet.conf') -Destination $stageDir
        [IO.File]::WriteAllText((Join-Path $stageDir 'git-commit.txt'), "$commit`r`n", [Text.UTF8Encoding]::new($false))

        $buildDevSbomPath = Join-Path $stageDir $buildDevSbomName
        & $osv scan source -r $buildRoot --format cyclonedx-1-6 --all-packages --output-file $buildDevSbomPath --verbosity error
        if ($LASTEXITCODE -notin @(0,1)) { throw "OSV scan failed: $LASTEXITCODE" }
        if (-not (Test-Path -LiteralPath $buildDevSbomPath)) { throw "OSV Scanner did not create $buildDevSbomName." }
        $buildDevBom = Get-Content -LiteralPath $buildDevSbomPath -Raw | ConvertFrom-Json -AsHashtable
        if (-not $buildDevBom.components.Count) { throw 'Empty build/dev SBOM.' }

        $componentByNameVersion = @{}
        foreach ($component in $buildDevBom.components) {
            $componentByNameVersion["$($component.name)|$($component.version)"] = $component
        }

        # Runtime Go packages are determined for the actual Windows target from
        # the packages reachable from the executable entry point. The source
        # scan above remains the complete build/dev bill, including tests and
        # development-only npm dependencies.
        $goModules = @(& (Join-Path $goBin 'go.exe') -C $buildRoot list -deps -f '{{if .Module}}{{.Module.Path}}@{{.Module.Version}}{{end}}' ./cmd/faucet)
        if ($LASTEXITCODE -ne 0) { throw "Could not enumerate Go runtime packages: $LASTEXITCODE" }
        $moduleName = 'github.com/faucetdb/faucet'
        $licenseManifest = @(Import-Csv -LiteralPath (Join-Path $buildRoot 'THIRD-PARTY-LICENSES.csv'))
        $licenseManifestKeys = @{}
        foreach ($row in $licenseManifest) { $licenseManifestKeys["$($row.ecosystem)|$($row.component)|$($row.version)"] = $row }
        $runtimeComponentsByRef = @{}
        foreach ($moduleRef in ($goModules | Where-Object { -not [string]::IsNullOrWhiteSpace($_) } | Sort-Object -Unique)) {
            $separator = $moduleRef.LastIndexOf('@')
            if ($separator -le 0) {
                throw "Unexpected module identity from go list: $moduleRef"
            }
            $modulePath = $moduleRef.Substring(0, $separator)
            if ($modulePath -eq $moduleName) { continue }
            if ($separator -ge ($moduleRef.Length - 1)) {
                throw "Unexpected module identity from go list: $moduleRef"
            }
            $moduleVersion = $moduleRef.Substring($separator + 1)
            if ($moduleVersion.StartsWith('v')) { $moduleVersion = $moduleVersion.Substring(1) }
            $component = $componentByNameVersion["$modulePath|$moduleVersion"]
            if ($null -eq $component) {
                throw "Go runtime module is missing from the full SBOM: $modulePath@$moduleVersion"
            }
            $licenseVersion = 'v' + $moduleVersion
            $licenseKey = "Go|$modulePath|$licenseVersion"
            $moduleLicenseDir = Join-Path (Join-Path (Join-Path $buildRoot 'licenses\go') ($modulePath -replace '/', '\')) $licenseVersion
            $moduleLicenseFiles = if (Test-Path -LiteralPath $moduleLicenseDir) { @(Get-ChildItem -LiteralPath $moduleLicenseDir -Recurse -File) } else { @() }
            if (-not $licenseManifestKeys.ContainsKey($licenseKey) -or -not $moduleLicenseFiles.Count) {
                throw "Runtime Go module is missing bundled third-party license material: $modulePath@$licenseVersion"
            }
            $runtimeComponent = ConvertFrom-Json -InputObject ($component | ConvertTo-Json -Depth 100) -AsHashtable
            $runtimeComponent.scope = 'required'
            $runtimeComponentsByRef[$runtimeComponent['bom-ref']] = $runtimeComponent
        }

        # package-lock's dev/devOptional markers exclude toolchain-only npm
        # packages such as Vite, TypeScript, Playwright, and css-what.
        $packageLock = Get-Content -LiteralPath (Join-Path $buildRoot 'ui\package-lock.json') -Raw | ConvertFrom-Json -AsHashtable
        foreach ($package in $packageLock.packages.GetEnumerator()) {
            $packagePath = [string]$package.Key
            $entry = $package.Value
            if ([string]::IsNullOrEmpty($packagePath) -or $entry.dev -eq $true -or $entry.devOptional -eq $true) { continue }
            if ([string]::IsNullOrWhiteSpace([string]$entry.version)) { continue }
            $marker = $packagePath.LastIndexOf('node_modules/')
            if ($marker -lt 0) { continue }
            $packageName = $packagePath.Substring($marker + 'node_modules/'.Length)
            $parts = $packageName.Split('/')
            if ($parts[0].StartsWith('@')) {
                if ($parts.Length -lt 2) { throw "Invalid scoped npm package path: $packagePath" }
                $packageName = $parts[0] + '/' + $parts[1]
            } else {
                $packageName = $parts[0]
            }
            $npmLicenseKey = "npm|$packageName|$($entry.version)"
            $npmLicenseDir = Join-Path (Join-Path (Join-Path $buildRoot 'licenses\npm') ($packageName -replace '/', '\')) $entry.version
            $npmLicenseFiles = if (Test-Path -LiteralPath $npmLicenseDir) { @(Get-ChildItem -LiteralPath $npmLicenseDir -Recurse -File) } else { @() }
            if (-not $licenseManifestKeys.ContainsKey($npmLicenseKey) -or -not $npmLicenseFiles.Count) {
                throw "Production npm module is missing bundled third-party license material: $packageName@$($entry.version)"
            }
            $component = $componentByNameVersion["$packageName|$($entry.version)"]
            if ($null -eq $component) {
                throw "Production npm dependency is missing from the full SBOM: $packageName@$($entry.version)"
            }
            $runtimeComponent = ConvertFrom-Json -InputObject ($component | ConvertTo-Json -Depth 100) -AsHashtable
            $runtimeComponent.scope = 'required'
            $runtimeComponentsByRef[$runtimeComponent['bom-ref']] = $runtimeComponent
        }
        if (-not $runtimeComponentsByRef.Count) { throw 'Runtime SBOM dependency selection returned no components.' }

        $runtimeInputPath = Join-Path $stageDir 'sbom-runtime-input.cdx.json'
        $runtimeAppRef = "pkg:generic/faucet@$releaseVersion"
        $runtimeInput = @{
            bomFormat = 'CycloneDX'
            specVersion = '1.6'
            serialNumber = "urn:uuid:$([Guid]::NewGuid())"
            version = 1
            metadata = @{ component = @{ 'bom-ref' = $runtimeAppRef; type = 'application'; name = 'faucet'; version = $releaseVersion; purl = $runtimeAppRef } }
            components = @($runtimeComponentsByRef.Values | Sort-Object { $_.name }, { $_.version })
        }
        [IO.File]::WriteAllText($runtimeInputPath, ($runtimeInput | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))

        $runtimeSbomPath = Join-Path $stageDir $runtimeSbomName
        & $osv scan source --sbom $runtimeInputPath --format cyclonedx-1-6 --all-packages --output-file $runtimeSbomPath --verbosity error
        if ($LASTEXITCODE -notin @(0,1)) { throw "OSV runtime SBOM scan failed: $LASTEXITCODE" }
        if (-not (Test-Path -LiteralPath $runtimeSbomPath)) { throw "OSV Scanner did not create $runtimeSbomName." }
        $runtimeBom = Get-Content -LiteralPath $runtimeSbomPath -Raw | ConvertFrom-Json -AsHashtable
        if (-not $runtimeBom.components.Count) { throw 'Empty runtime SBOM.' }

        $sbomProperties = @(
            @{ name = 'git.commit'; value = $commit },
            @{ name = 'go.version'; value = 'go1.27.5' },
            @{ name = 'target'; value = 'windows/amd64' }
        )
        $buildDevBom.metadata = @{
            timestamp = $built
            component = @{ 'bom-ref' = "pkg:generic/faucet@$releaseVersion"; type = 'application'; name = 'faucet'; version = $releaseVersion; purl = "pkg:generic/faucet@$releaseVersion" }
            properties = @($sbomProperties + @{ name = 'sbom.scope'; value = 'build-dev: recursive OSV source scan with all packages' })
        }
        $runtimeBom.metadata = @{
            timestamp = $built
            component = @{ 'bom-ref' = "pkg:generic/faucet@$releaseVersion"; type = 'application'; name = 'faucet'; version = $releaseVersion; purl = "pkg:generic/faucet@$releaseVersion" }
            properties = @($sbomProperties +
                @{ name = 'sbom.scope'; value = 'runtime: Go target package graph plus non-dev ui/package-lock.json dependencies' },
                @{ name = 'runtime.go.module_count'; value = [string](($runtimeBom.components | Where-Object { $_.purl -like 'pkg:golang/*' }).Count) },
                @{ name = 'runtime.npm.package_count'; value = [string](($runtimeBom.components | Where-Object { $_.purl -like 'pkg:npm/*' }).Count) }
            )
        }
        [IO.File]::WriteAllText($buildDevSbomPath, ($buildDevBom | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
        [IO.File]::WriteAllText($runtimeSbomPath, ($runtimeBom | ConvertTo-Json -Depth 100), [Text.UTF8Encoding]::new($false))
        Remove-Item -LiteralPath $runtimeInputPath -Force

        $goVersion = (& (Join-Path $goBin 'go.exe') version).Trim()
        $nodeVersion = (& (Join-Path $nodeBin 'node.exe') --version).Trim()
        $npmVersion = (& $npm --version).Trim()
        $osvVersion = ((& $osv --version 2>&1) -join "`n").Trim()
        $buildRecord = [ordered]@{
            format = 'faucet.windows-build-record'
            record_version = '1.0.0'
            version = $releaseVersion
            git_commit = $commit
            build_time = $built
            target = 'windows/amd64'
            cgo_enabled = '0'
            tools = @{ go = $goVersion; node = $nodeVersion; npm = $npmVersion; osv_scanner = $osvVersion }
            steps = @(
                'npm ci (ui)',
                'npm run build (ui)',
                'go build -trimpath -buildvcs=false -ldflags "-s -w -X main.version=<version> -X main.commit=<commit> -X main.date=<build_time>" -o faucet.exe ./cmd/faucet',
                'OSV Scanner recursive source scan with all packages -> sbom-build-dev.cdx.json',
                'OSV Scanner target Go package graph plus non-dev npm dependencies -> sbom-runtime.cdx.json'
            )
            outputs = @{
                executable = @{ name = $exeName; sha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $exePath).Hash.ToLowerInvariant() }
                runtime_sbom = @{ name = $runtimeSbomName; components = $runtimeBom.components.Count; vulnerabilities = $runtimeBom.vulnerabilities.Count; sha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $runtimeSbomPath).Hash.ToLowerInvariant() }
                build_dev_sbom = @{ name = $buildDevSbomName; components = $buildDevBom.components.Count; vulnerabilities = $buildDevBom.vulnerabilities.Count; vulnerability_ids = @($buildDevBom.vulnerabilities | ForEach-Object { $_.id }); sha256 = (Get-FileHash -Algorithm SHA256 -LiteralPath $buildDevSbomPath).Hash.ToLowerInvariant() }
                zip = @{ name = $zipName; sha256 = 'See the adjacent .sha256 sidecar and checksums.txt (the ZIP contains this record).' }
            }
        }
        $buildRecordPath = Join-Path $stageDir 'build-record.json'
        [IO.File]::WriteAllText($buildRecordPath, ($buildRecord | ConvertTo-Json -Depth 20), [Text.UTF8Encoding]::new($false))

        $resolvedBuildRoot = (Resolve-Path -LiteralPath $buildRoot).Path
        $resolvedStageRoot = (Resolve-Path -LiteralPath $stageDir).Path
        if (-not $resolvedBuildRoot.StartsWith($resolvedStageRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Refusing to remove build snapshot outside staging: $resolvedBuildRoot" }
        Remove-Item -LiteralPath $resolvedBuildRoot -Recurse -Force

        $checksums = foreach ($file in (Get-ChildItem -LiteralPath $stageDir -Recurse -File | Sort-Object { [IO.Path]::GetRelativePath($stageDir, $_.FullName).Replace('\', '/') })) {
            $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $file.FullName).Hash.ToLowerInvariant()
            $relativePath = [IO.Path]::GetRelativePath($stageDir, $file.FullName).Replace('\', '/')
            "$hash  $relativePath"
        }
        $checksums | Set-Content -Encoding ascii (Join-Path $stageDir 'checksums.txt')

        $versionInfo = (& $exePath version --json | ConvertFrom-Json)
        if ($versionInfo.version -ne $releaseVersion -or $versionInfo.commit -ne $commit -or $versionInfo.os -ne 'windows' -or $versionInfo.arch -ne 'amd64') { throw "Built EXE identity mismatch: $($versionInfo | ConvertTo-Json -Compress)" }
        $zipPath = Join-Path $releaseStageDir $zipName
        Compress-Archive -Path (Join-Path $stageDir '*') -DestinationPath $zipPath -CompressionLevel Optimal

        Copy-Item -LiteralPath $exePath -Destination (Join-Path $releaseStageDir $exeName)
        Copy-Item -LiteralPath $runtimeSbomPath,$buildDevSbomPath,$buildRecordPath,(Join-Path $stageDir 'git-commit.txt'),(Join-Path $stageDir 'CHANGELOG.md'),(Join-Path $stageDir 'checksums.txt') -Destination $releaseStageDir
        $exeHash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $releaseStageDir $exeName)).Hash.ToLowerInvariant()
        $zipHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $zipPath).Hash.ToLowerInvariant()
        "$exeHash  $exeName" | Set-Content -Encoding ascii (Join-Path $releaseStageDir ($exeName + '.sha256'))
        "$zipHash  $zipName" | Set-Content -Encoding ascii (Join-Path $releaseStageDir ($zipName + '.sha256'))
        $releaseIdentity = @(
            'Faucet Windows x64 candidate deployment manifest'
            "version=$releaseVersion"
            "commit=$commit"
            'target=windows/amd64'
            "executable=$exeName"
            "exe_sha256=$exeHash"
            "zip=$zipName"
            "zip_sha256=$zipHash"
            "runtime_sbom_components=$($runtimeBom.components.Count)"
            "runtime_sbom_vulnerabilities=$($runtimeBom.vulnerabilities.Count)"
            "build_dev_sbom_components=$($buildDevBom.components.Count)"
            "build_dev_sbom_vulnerabilities=$($buildDevBom.vulnerabilities.Count)"
            "build_record_sha256=$((Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $releaseStageDir 'build-record.json')).Hash.ToLowerInvariant())"
        )
        [IO.File]::WriteAllText((Join-Path $releaseStageDir 'RC2-DEPLOYMENT-MANIFEST.txt'),($releaseIdentity -join "`r`n") + "`r`n",[Text.UTF8Encoding]::new($false))
        if (Test-Path -LiteralPath $releaseRoot) { throw "Refusing to overwrite an existing release output path: $releaseRoot" }
        Move-Item -LiteralPath $releaseStageDir -Destination $releaseRoot
        $releaseStageDir = ''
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
    if ($releaseStageDir -and (Test-Path -LiteralPath $releaseStageDir)) {
        $resolvedReleaseStage = (Resolve-Path -LiteralPath $releaseStageDir).Path
        $resolvedBase = (Resolve-Path -LiteralPath $stageBase).Path
        if (-not $resolvedReleaseStage.StartsWith($resolvedBase + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Refusing to remove output staging directory outside release staging: $resolvedReleaseStage" }
        Remove-Item -LiteralPath $resolvedReleaseStage -Recurse -Force
    }
}

