@echo off
setlocal
cd /d "%~dp0"

if not exist ".env" (
  echo Application configuration is missing. Repair or reinstall the application.
  pause
  exit /b 1
)
if not exist "runtime\python.exe" (
  echo The bundled Python runtime is missing. Repair or reinstall the application.
  pause
  exit /b 1
)
if not exist "ffmpeg\ffmpeg.exe" (
  echo FFmpeg is missing. Repair or reinstall the application.
  pause
  exit /b 1
)
if not exist "ffmpeg\ffprobe.exe" (
  echo FFprobe is missing. Repair or reinstall the application.
  pause
  exit /b 1
)
if not exist "scripts\detect_faces.py" (
  echo Face detection script is missing. Repair or reinstall the application.
  pause
  exit /b 1
)

set "PATH=%CD%\runtime;%CD%\ffmpeg;%PATH%"
set "PIPER_PYTHON=%CD%\runtime\python.exe"
set "OPENCV_PYTHON=%CD%\runtime\python.exe"

set "PS_EXE=%SystemRoot%\System32\WindowsPowerShell\v1.0\powershell.exe"
if not exist "%PS_EXE%" set "PS_EXE=powershell"

"%PS_EXE%" -NoProfile -ExecutionPolicy Bypass -Command ^
  "$ErrorActionPreference = 'SilentlyContinue';" ^
  "function Test-Studio([string]$url) {" ^
  "  if ([string]::IsNullOrWhiteSpace($url)) { return $false }" ^
  "  try {" ^
  "    $req = [System.Net.WebRequest]::Create($url.TrimEnd('/') + '/api/health');" ^
  "    $req.Proxy = $null;" ^
  "    $req.Timeout = 1000;" ^
  "    $resp = $req.GetResponse();" ^
  "    $sr = New-Object System.IO.StreamReader($resp.GetResponseStream());" ^
  "    $body = $sr.ReadToEnd();" ^
  "    $sr.Close(); $resp.Close();" ^
  "    return ($body -like '*AI ADS Studio*')" ^
  "  } catch { return $false }" ^
  "}" ^
  "$urlFile = Join-Path $PWD 'storage\server-url.txt';" ^
  "$existing = @();" ^
  "if (Test-Path $urlFile) { $existing += (Get-Content $urlFile -Raw).Trim() };" ^
  "$existing += 'http://127.0.0.1:8080';" ^
  "foreach ($u in $existing) {" ^
  "  if (Test-Studio $u) { Start-Process $u; exit 0 }" ^
  "}" ^
  "if (Test-Path $urlFile) { Remove-Item $urlFile -Force -ErrorAction SilentlyContinue };" ^
  "try {" ^
  "  $proc = Start-Process -FilePath (Join-Path $PWD 'AI-ADS-Studio.exe') -WorkingDirectory $PWD -WindowStyle Minimized -PassThru -ErrorAction Stop;" ^
  "} catch {" ^
  "  Write-Host ('Failed to launch AI-ADS-Studio.exe: ' + $_.Exception.Message) -ForegroundColor Red;" ^
  "  exit 1" ^
  "}" ^
  "$readyUrl = $null;" ^
  "for ($i = 0; $i -lt 40; $i++) {" ^
  "  $candidates = @();" ^
  "  if (Test-Path $urlFile) { $candidates += (Get-Content $urlFile -Raw).Trim() };" ^
  "  $candidates += 'http://127.0.0.1:8080';" ^
  "  foreach ($u in ($candidates | Select-Object -Unique)) {" ^
  "    if (Test-Studio $u) { $readyUrl = $u; break }" ^
  "  }" ^
  "  if ($readyUrl) { break };" ^
  "  if ($proc.HasExited) { break };" ^
  "  Start-Sleep -Milliseconds 500" ^
  "}" ^
  "if ($readyUrl) { Start-Process $readyUrl; exit 0 };" ^
  "Write-Host 'AI ADS Studio did not start.' -ForegroundColor Red;" ^
  "if ($proc.HasExited) { Write-Host ('Server process exited early with code: ' + $proc.ExitCode) -ForegroundColor Yellow };" ^
  "$logFile = Join-Path $PWD 'storage\server.log';" ^
  "if (Test-Path $logFile) {" ^
  "  Write-Host '--- Recent server.log ---' -ForegroundColor Yellow;" ^
  "  Get-Content $logFile -Tail 30" ^
  "} else {" ^
  "  Write-Host 'No storage\server.log was created. Antivirus/SmartScreen or missing permissions may have blocked AI-ADS-Studio.exe.' -ForegroundColor Yellow" ^
  "}" ^
  "exit 1"
if errorlevel 1 pause
