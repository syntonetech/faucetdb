param(
    [Parameter(Mandatory = $true)][string]$ArchivePath
)

$ErrorActionPreference = 'Stop'
$ArchivePath = (Resolve-Path -LiteralPath $ArchivePath).Path
$smokeRoot = Join-Path $env:TEMP ('faucet-windows-smoke-66-rc3-' + [Guid]::NewGuid().ToString('N'))
$packageDir = Join-Path $smokeRoot 'package'
$dataDir = Join-Path $smokeRoot 'Data'
$configPath = Join-Path $smokeRoot 'faucet.yaml'
$process = $null
$http = $null
Add-Type -AssemblyName System.Net.Http

try {
    New-Item -ItemType Directory -Path $packageDir,$dataDir -Force | Out-Null
    Expand-Archive -LiteralPath $ArchivePath -DestinationPath $packageDir
    $exe = Join-Path $packageDir 'faucet.exe'
    $templatePath = Join-Path $packageDir 'faucet.yaml.example'
    if (-not (Test-Path -LiteralPath $exe) -or -not (Test-Path -LiteralPath $templatePath)) { throw 'Archive is missing faucet.exe or faucet.yaml.example.' }

    $version = (& $exe version --json | ConvertFrom-Json)
    if ($version.version -ne 'v0.1.15-syntone.6.6-rc3' -or $version.os -ne 'windows' -or $version.arch -ne 'amd64') { throw "Unexpected EXE identity: $($version | ConvertTo-Json -Compress)" }
    foreach ($required in @('sbom-runtime.cdx.json','sbom-build-dev.cdx.json','git-commit.txt','build-record.json','checksums.txt','THIRD-PARTY-NOTICES.md','THIRD-PARTY-LICENSES.csv')) {
        if (-not (Test-Path -LiteralPath (Join-Path $packageDir $required))) { throw "Archive is missing $required." }
    }
    $packageCommit = (Get-Content -LiteralPath (Join-Path $packageDir 'git-commit.txt') -Raw).Trim()
    if ($version.commit -ne $packageCommit) { throw "EXE commit $($version.commit) does not match package commit $packageCommit." }
    $buildRecord = Get-Content -LiteralPath (Join-Path $packageDir 'build-record.json') -Raw | ConvertFrom-Json
    if ($buildRecord.version -ne $version.version -or $buildRecord.git_commit -ne $version.commit) { throw 'Build record identity does not match the executable.' }
    foreach ($line in (Get-Content -LiteralPath (Join-Path $packageDir 'checksums.txt'))) {
        if ($line -notmatch '^([0-9a-fA-F]{64})  (.+)$') { throw "Invalid package checksum entry: $line" }
        $expected = $Matches[1].ToLowerInvariant()
        $name = $Matches[2]
        $path = Join-Path $packageDir $name
        if (-not (Test-Path -LiteralPath $path) -or (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant() -ne $expected) { throw "Package checksum mismatch: $name" }
    }
    $zipSidecar = $ArchivePath + '.sha256'
    if (-not (Test-Path -LiteralPath $zipSidecar)) { throw 'ZIP SHA-256 sidecar is missing.' }
    $zipLine = (Get-Content -LiteralPath $zipSidecar -Raw).Trim()
    if ($zipLine -notmatch '^([0-9a-fA-F]{64})\s+(.+)$' -or $Matches[1].ToLowerInvariant() -ne (Get-FileHash -Algorithm SHA256 -LiteralPath $ArchivePath).Hash.ToLowerInvariant()) { throw 'ZIP SHA-256 sidecar does not match the archive.' }
    $publishedExe = Join-Path (Split-Path -Parent $ArchivePath) 'faucet_v0.1.15-syntone.6.6-rc3_windows_amd64.exe'
    $exeSidecar = $publishedExe + '.sha256'
    if (-not (Test-Path -LiteralPath $publishedExe) -or -not (Test-Path -LiteralPath $exeSidecar)) { throw 'Standalone EXE or its SHA-256 sidecar is missing.' }
    $exeLine = (Get-Content -LiteralPath $exeSidecar -Raw).Trim()
    if ($exeLine -notmatch '^([0-9a-fA-F]{64})\s+(.+)$' -or $Matches[1].ToLowerInvariant() -ne (Get-FileHash -Algorithm SHA256 -LiteralPath $publishedExe).Hash.ToLowerInvariant()) { throw 'EXE SHA-256 sidecar does not match the executable.' }
    if ((Get-FileHash -Algorithm SHA256 -LiteralPath $publishedExe).Hash -ne (Get-FileHash -Algorithm SHA256 -LiteralPath $exe).Hash) { throw 'Standalone EXE does not match the archive executable.' }

    $runtimeConfig = (Get-Content -LiteralPath $templatePath -Raw).Replace("  allowed_hosts: []", "  allowed_hosts:`r`n    - faucet.example.com")
    [IO.File]::WriteAllText($configPath, $runtimeConfig, [Text.UTF8Encoding]::new($false))

    $null = & $exe --data-dir $dataDir --config $configPath role create --name release-smoke --verbs GET 2>&1
    if ($LASTEXITCODE -ne 0) { throw 'Failed to create isolated smoke role (startup should also apply SQLite migrations).' }
    $keyOutput = (& $exe --data-dir $dataDir --config $configPath key create --role release-smoke 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) { throw 'Failed to create isolated smoke API key.' }
    $keyMatch = [Regex]::Match($keyOutput, '(?m)^\s*Key:\s*(faucet_[0-9a-f]+)\s*$')
    if (-not $keyMatch.Success) { throw 'CLI did not return a recognizable API key.' }
    $apiKey = $keyMatch.Groups[1].Value

    $listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
    $listener.Start()
    $port = ([Net.IPEndPoint]$listener.LocalEndpoint).Port
    $listener.Stop()
    $commandLine = "`"$exe`" serve --host 127.0.0.1 --port $port --data-dir `"$dataDir`" --config `"$configPath`" --foreground < NUL"
    $stdout = Join-Path $smokeRoot 'stdout.txt'
    $stderr = Join-Path $smokeRoot 'stderr.txt'
    $process = Start-Process -FilePath $env:ComSpec -ArgumentList "/d /s /c `"$commandLine`"" -WindowStyle Hidden -RedirectStandardOutput $stdout -RedirectStandardError $stderr -PassThru
    $baseUrl = "http://127.0.0.1:$port"
    $http = New-Object System.Net.Http.HttpClient

    $healthy = $false
    for ($attempt = 0; $attempt -lt 60; $attempt++) {
        try {
            $health = $http.GetAsync($baseUrl + '/healthz').GetAwaiter().GetResult()
            if ([int]$health.StatusCode -eq 200) { $healthy = $true; break }
        }
        catch { Start-Sleep -Milliseconds 250 }
    }
    if (-not $healthy) { throw 'Health endpoint did not return 200.' }

    $rootResponse = $http.GetAsync($baseUrl + '/').GetAwaiter().GetResult()
    $rootHtml = $rootResponse.Content.ReadAsStringAsync().GetAwaiter().GetResult()
    $bundlePath = [Regex]::Match($rootHtml, 'src="([^"]+\.js)"').Groups[1].Value
    if (-not $bundlePath) { throw 'Root page did not reference the embedded JavaScript bundle.' }
    $bundle = $http.GetStringAsync($baseUrl + $bundlePath).GetAwaiter().GetResult()
    if (-not $bundle.Contains('欢迎使用 Faucet') -or -not $bundle.Contains('Sign in to Faucet')) { throw 'Embedded UI does not contain both Chinese and English locale text.' }

    foreach ($routePath in @('/business-knowledge', '/roles', '/api-keys', '/mcp-config')) {
        $routeRequest = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Get, $baseUrl + $routePath)
        $routeRequest.Headers.Accept.ParseAdd('text/html,application/xhtml+xml')
        $routeResponse = $http.SendAsync($routeRequest).GetAwaiter().GetResult()
        $routeBody = $routeResponse.Content.ReadAsStringAsync().GetAwaiter().GetResult()
        if ([int]$routeResponse.StatusCode -ne 200 -or -not $routeBody.Contains('<div id="app">')) { throw "Embedded SPA route $routePath returned $([int]$routeResponse.StatusCode) or not the SPA entrypoint." }
    }
    $missingAssetResponse = $http.GetAsync($baseUrl + '/assets/missing-rc3-smoke.js').GetAwaiter().GetResult()
    if ([int]$missingAssetResponse.StatusCode -ne 404) { throw "Missing static asset returned $([int]$missingAssetResponse.StatusCode), expected 404." }

    $anonymousResponse = $http.GetAsync($baseUrl + '/mcp').GetAwaiter().GetResult()
    if ([int]$anonymousResponse.StatusCode -ne 401) { throw "Anonymous MCP status was $([int]$anonymousResponse.StatusCode), expected 401." }

    $initialize = @{
        jsonrpc = '2.0'; id = 1; method = 'initialize'
        params = @{ protocolVersion = '2025-03-26'; capabilities = @{}; clientInfo = @{ name = 'faucet-windows-smoke'; version = '1' } }
    } | ConvertTo-Json -Depth 10 -Compress
    $request = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Post, $baseUrl + '/mcp')
    $request.Headers.Host = 'faucet.example.com'
    $request.Headers.Accept.ParseAdd('application/json')
    $request.Headers.Accept.ParseAdd('text/event-stream')
    $request.Headers.Add('X-API-Key', $apiKey)
    $request.Headers.Add('X-Forwarded-Host', 'faucet.example.com')
    $request.Content = [System.Net.Http.StringContent]::new($initialize, [Text.Encoding]::UTF8, 'application/json')
    $initializeResponse = $http.SendAsync($request).GetAwaiter().GetResult()
    $initializeBody = $initializeResponse.Content.ReadAsStringAsync().GetAwaiter().GetResult()
    if ([int]$initializeResponse.StatusCode -ne 200) { throw "Authorized MCP initialize status was $([int]$initializeResponse.StatusCode): $initializeBody" }
    $initializeResult = $initializeBody | ConvertFrom-Json
    if (-not $initializeResult.result.serverInfo.name) { throw "MCP initialize response has no serverInfo: $initializeBody" }

    $badHost = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Post, $baseUrl + '/mcp')
    $badHost.Headers.Host = 'attacker.invalid'
    $badHost.Headers.Accept.ParseAdd('application/json')
    $badHost.Headers.Add('X-API-Key', $apiKey)
    $badHost.Headers.Add('X-Forwarded-Host', 'faucet.example.com')
    $badHost.Content = [System.Net.Http.StringContent]::new($initialize, [Text.Encoding]::UTF8, 'application/json')
    $badHostResponse = $http.SendAsync($badHost).GetAwaiter().GetResult()
    if ([int]$badHostResponse.StatusCode -ne 403) { throw "Unlisted Host status was $([int]$badHostResponse.StatusCode), expected 403." }

    "version=$($version.version) commit=$($version.commit) windows=$($version.os)/$($version.arch) sha256=verified sqlite_migrations=started health=200 spa_routes_200=/business-knowledge,/roles,/api-keys,/mcp-config missing_asset=404 anonymous_mcp=401 authorized_initialize=200 rejected_host=403 embedded_ui_locales=zh-CN,en-US"
}
finally {
    if ($http) { $http.Dispose() }
    if ($process -and (Get-Process -Id $process.Id -ErrorAction SilentlyContinue)) { $null = & taskkill.exe /PID $process.Id /T /F }
    if (Test-Path -LiteralPath $smokeRoot) {
        $resolvedSmokeRoot = (Resolve-Path -LiteralPath $smokeRoot).Path
        $tempRoot = (Resolve-Path -LiteralPath $env:TEMP).Path
        if (-not $resolvedSmokeRoot.StartsWith($tempRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase)) { throw "Refusing to remove smoke directory outside TEMP: $resolvedSmokeRoot" }
        Remove-Item -LiteralPath $resolvedSmokeRoot -Recurse -Force
    }
}
