@echo off
setlocal

if "%HTTP_PLATFORM_PORT%"=="" (
  echo HttpPlatformHandler did not provide HTTP_PLATFORM_PORT 1>&2
  exit /b 2
)

"C:\Faucet\Web\faucet.exe" serve --host 127.0.0.1 --port %HTTP_PLATFORM_PORT% --data-dir "C:\Faucet\Data" --config "C:\Faucet\Config\faucet.yaml" --foreground < NUL
exit /b %ERRORLEVEL%
