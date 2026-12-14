param(
    [Parameter(Mandatory = $true)][string]$ArchivePath
)

$ErrorActionPreference = 'Stop'
$ArchivePath = (Resolve-Path -LiteralPath $ArchivePath).Path
$smokeRoot = Join-Path $env:TEMP ('faucet-windows-smoke-' + [Guid]::NewGuid().ToString('N'))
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
    if (-not (Test-Path -LiteralPath $exe) -or -not (Test-Path -LiteralPath $templatePath)) { throw 'The archive is missing faucet.exe or faucet.yaml.example.' }

    $version = (& $exe version --json | ConvertFrom-Json)
    if ($version.version -ne 'v0.1.15-syntone.6.3' -or $version.os -ne 'windows' -or $version.arch -ne 'amd64') { throw "Unexpected EXE identity: $($version | ConvertTo-Json -Compress)" }

    $runtimeConfig = (Get-Content -LiteralPath $templatePath -Raw).Replace("  allowed_hosts: []", "  allowed_hosts:`r`n    - faucet.di.syntone.cc")
    [IO.File]::WriteAllText($configPath, $runtimeConfig, [Text.UTF8Encoding]::new($false))

    $null = & $exe --data-dir $dataDir --config $configPath role create --name release-smoke --verbs GET 2>&1
    if ($LASTEXITCODE -ne 0) { throw 'Failed to create the isolated smoke-test role.' }
    $keyOutput = (& $exe --data-dir $dataDir --config $configPath key create --role release-smoke 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0) { throw 'Failed to create the isolated smoke-test API key.' }
    $keyMatch = [Regex]::Match($keyOutput, '(?m)^\s*Key:\s*(faucet_[0-9a-f]+)\s*$')
    if (-not $keyMatch.Success) { throw 'The CLI did not return a recognizable API key.' }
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
    if (-not $bundlePath) { throw 'The root page did not reference its embedded JavaScript bundle.' }
    $bundle = $http.GetStringAsync($baseUrl + $bundlePath).GetAwaiter().GetResult()
    if (-not $bundle.Contains('欢迎使用 Faucet') -or -not $bundle.Contains('Sign in to Faucet')) { throw 'The embedded UI does not contain both Chinese and English locale text.' }

    $anonymousResponse = $http.GetAsync($baseUrl + '/mcp').GetAwaiter().GetResult()
    if ([int]$anonymousResponse.StatusCode -ne 401) { throw "Anonymous MCP request status was $([int]$anonymousResponse.StatusCode), expected 401." }

    $initialize = @{
        jsonrpc = '2.0'
        id = 1
        method = 'initialize'
        params = @{
            protocolVersion = '2025-03-26'
            capabilities = @{}
            clientInfo = @{ name = 'faucet-windows-smoke'; version = '1' }
        }
    } | ConvertTo-Json -Depth 10 -Compress
    $request = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Post, $baseUrl + '/mcp')
    $request.Headers.Host = 'faucet.di.syntone.cc'
    $request.Headers.Accept.ParseAdd('application/json')
    $request.Headers.Accept.ParseAdd('text/event-stream')
    $request.Headers.Add('X-API-Key', $apiKey)
    $request.Headers.Add('X-Forwarded-Host', 'faucet.di.syntone.cc')
    $request.Content = [System.Net.Http.StringContent]::new($initialize, [Text.Encoding]::UTF8, 'application/json')
    $initializeResponse = $http.SendAsync($request).GetAwaiter().GetResult()
    $initializeBody = $initializeResponse.Content.ReadAsStringAsync().GetAwaiter().GetResult()
    if ([int]$initializeResponse.StatusCode -ne 200) { throw "Authorized MCP initialize status was $([int]$initializeResponse.StatusCode): $initializeBody" }
    $initializeResult = $initializeBody | ConvertFrom-Json
    if (-not $initializeResult.result.serverInfo.name) { throw "MCP initialize response has no serverInfo: $initializeBody" }

    $rejectedRequest = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Post, $baseUrl + '/mcp')
    $rejectedRequest.Headers.Host = 'attacker.invalid'
    $rejectedRequest.Headers.Accept.ParseAdd('application/json')
    $rejectedRequest.Headers.Add('X-API-Key', $apiKey)
    $rejectedRequest.Headers.Add('X-Forwarded-Host', 'faucet.di.syntone.cc')
    $rejectedRequest.Content = [System.Net.Http.StringContent]::new($initialize, [Text.Encoding]::UTF8, 'application/json')
    $rejectedResponse = $http.SendAsync($rejectedRequest).GetAwaiter().GetResult()
    if ([int]$rejectedResponse.StatusCode -ne 403) { throw "Unlisted Host status was $([int]$rejectedResponse.StatusCode), expected 403." }

    $modernGet = [System.Net.Http.HttpRequestMessage]::new([System.Net.Http.HttpMethod]::Get, $baseUrl + '/mcp')
    $modernGet.Headers.Add('X-API-Key', $apiKey)
    $modernGet.Headers.Add('Mcp-Protocol-Version', '2026-07-28')
    $modernGetResponse = $http.SendAsync($modernGet).GetAwaiter().GetResult()
    if ([int]$modernGetResponse.StatusCode -ne 405) { throw "Modern MCP GET status was $([int]$modernGetResponse.StatusCode), expected 405." }

    "version=$($version.version) commit=$($version.commit) windows=$($version.os)/$($version.arch) health=200 anonymous_mcp=401 authorized_initialize=200 modern_get=405 proxy_host=faucet.di.syntone.cc rejected_host=403 ui_locales=zh-CN,en-US"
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
