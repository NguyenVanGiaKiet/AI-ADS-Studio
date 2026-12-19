$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$frontendDir = Join-Path $repoRoot "frontend"
$backendDir = Join-Path $repoRoot "backend"
$modelsDir = Join-Path $backendDir "models"
$releaseDir = Join-Path $backendDir "release"
$stageDir = Join-Path $env:TEMP ("ai-ads-studio-" + [guid]::NewGuid().ToString("N"))
$webDir = Join-Path $stageDir "web"
$runtimeDir = Join-Path $stageDir "runtime"
$ffmpegDir = Join-Path $stageDir "ffmpeg"
$innoCompiler = Join-Path $env:LOCALAPPDATA "Programs\Inno Setup 6\ISCC.exe"
$innoTemplate = Join-Path $PSScriptRoot "windows\installer.iss"
$pythonRuntimeVersion = "3.13.4"
$pythonRuntimeArchive = "python-$pythonRuntimeVersion-embed-amd64.zip"
$pythonRuntimeUrl = "https://www.python.org/ftp/python/$pythonRuntimeVersion/$pythonRuntimeArchive"
$pythonExecutable = (Get-Command python -ErrorAction Stop).Source
$ffmpegExecutable = (Get-Command ffmpeg -ErrorAction Stop).Source
$ffprobeExecutable = (Get-Command ffprobe -ErrorAction Stop).Source

foreach ($command in @("go", "npm", "python")) {
    if (-not (Get-Command $command -ErrorAction SilentlyContinue)) {
        throw "Required build tool '$command' was not found in PATH."
    }
}
$pythonMinor = (& $pythonExecutable -c "import sys; print(f'{sys.version_info.major}.{sys.version_info.minor}')").Trim()
if ($LASTEXITCODE -ne 0 -or $pythonMinor -ne "3.13") {
    throw "Python 3.13 is required to install packages compatible with the bundled Python $pythonRuntimeVersion runtime (found: '$pythonMinor')."
}
if (-not (Test-Path $innoCompiler)) {
    throw "Inno Setup compiler was not found at '$innoCompiler'. Install Inno Setup 6 first."
}
if (-not (Test-Path $innoTemplate)) {
    throw "Inno Setup script template is missing: $innoTemplate"
}

$requiredModels = @(
    "vi_VN-vais1000-medium.onnx",
    "vi_VN-vais1000-medium.onnx.json",
    "vi_VN-25hours_single-low.onnx",
    "vi_VN-25hours_single-low.onnx.json",
    "vi_VN-csa-voice-piper-v3-medium.onnx",
    "vi_VN-csa-voice-piper-v3-medium.onnx.json"
)
foreach ($model in $requiredModels) {
    if (-not (Test-Path (Join-Path $modelsDir $model))) {
        throw "Required voice model file is missing: $model"
    }
}

$backendEnv = Join-Path $backendDir ".env"
if (-not (Test-Path $backendEnv)) {
    throw "The current backend/.env is required to package the configured API keys."
}
$envLines = Get-Content $backendEnv
$groqKeyLine = $envLines | Where-Object { $_ -match '^\s*GROQ_API_KEY\s*=\s*(.+?)\s*$' } | Select-Object -First 1
if (-not $groqKeyLine) {
    throw "No GROQ_API_KEY is configured in backend/.env."
}
$groqKey = [regex]::Match($groqKeyLine, '^\s*GROQ_API_KEY\s*=\s*(.+?)\s*$').Groups[1].Value.Trim().Trim([char[]]@('"', "'"))
if (-not $groqKey -or $groqKey -match '^(your_|replace-|changeme)') {
    throw "GROQ_API_KEY in backend/.env is empty or still a placeholder."
}
if ($groqKey.Contains("`r") -or $groqKey.Contains("`n")) {
    throw "GROQ_API_KEY must be a single-line value."
}
$groqModelLine = $envLines | Where-Object { $_ -match '^\s*GROQ_MODEL\s*=\s*(.+?)\s*$' } | Select-Object -First 1
$groqModel = if ($groqModelLine) {
    [regex]::Match($groqModelLine, '^\s*GROQ_MODEL\s*=\s*(.+?)\s*$').Groups[1].Value.Trim().Trim([char[]]@('"', "'"))
} else {
    "qwen/qwen3.8-27b"
}
if ($groqModel.Contains("`r") -or $groqModel.Contains("`n")) {
    throw "GROQ_MODEL must be a single-line value."
}

$payosVariables = @(
    "PAYOS_CLIENT_ID",
    "PAYOS_API_KEY",
    "PAYOS_CHECKSUM_KEY"
)
$payosSettings = @{}
foreach ($settingName in $payosVariables) {
    $settingPattern = '^\s*{0}\s*=\s*(.*?)\s*$' -f [regex]::Escape($settingName)
    $settingLine = $envLines | Where-Object { $_ -match $settingPattern } | Select-Object -First 1
    $settingValue = if ($settingLine) {
        [regex]::Match($settingLine, $settingPattern).Groups[1].Value.Trim().Trim([char[]]@('"', "'"))
    } else {
        ""
    }
    $payosSettings[$settingName] = $settingValue
}
$missingPayosSettings = @($payosVariables | Where-Object { [string]::IsNullOrWhiteSpace($payosSettings[$_]) })
if ($missingPayosSettings.Count -gt 0) {
    throw "Configure PAYOS_CLIENT_ID, PAYOS_API_KEY, and PAYOS_CHECKSUM_KEY in backend/.env before building the release."
}
if ($payosSettings["PAYOS_CLIENT_ID"] -match '^(your_|replace-|changeme)' -or
    $payosSettings["PAYOS_API_KEY"] -match '^(your_|replace-|changeme)' -or
    $payosSettings["PAYOS_CHECKSUM_KEY"] -match '^(your_|replace-|changeme)') {
    throw "One or more PayOS credentials in backend/.env still contain placeholder values."
}
$redirectVariables = @("PAYOS_RETURN_URL", "PAYOS_CANCEL_URL")
foreach ($redirectVariable in $redirectVariables) {
    $settingPattern = '^\s*{0}\s*=\s*(.*?)\s*$' -f [regex]::Escape($redirectVariable)
    $settingLine = $envLines | Where-Object { $_ -match $settingPattern } | Select-Object -First 1
    $settingValue = if ($settingLine) {
        [regex]::Match($settingLine, $settingPattern).Groups[1].Value.Trim().Trim([char[]]@('"', "'"))
    } else {
        ""
    }
    if ($settingValue -eq "https://your-domain.example/billing") {
        $settingValue = ""
    }
    if ($settingValue -and $settingValue -notmatch '^https?://[^/\s]+(?:[/?#].*)?$') {
        throw "$redirectVariable must be an absolute HTTP or HTTPS URL when specified."
    }
    $payosSettings[$redirectVariable] = if ($settingValue) { $settingValue } else { "http://127.0.0.1:8080/" }
}

New-Item -ItemType Directory -Path $stageDir | Out-Null
try {
    Push-Location $frontendDir
    try {
        npm run build
        if ($LASTEXITCODE -ne 0) {
            throw "Frontend build failed."
        }
    }
    finally {
        Pop-Location
    }

    New-Item -ItemType Directory -Path $webDir | Out-Null
    Copy-Item (Join-Path $frontendDir "dist\*") $webDir -Recurse -Force

    Push-Location $backendDir
    try {
        go build -trimpath -ldflags="-s -w" -o (Join-Path $stageDir "AI-ADS-Studio.exe") .
        if ($LASTEXITCODE -ne 0) {
            throw "Backend build failed."
        }
    }
    finally {
        Pop-Location
    }

    $stageModelsDir = Join-Path $stageDir "models"
    New-Item -ItemType Directory -Path $stageModelsDir | Out-Null
    foreach ($model in $requiredModels) {
        Copy-Item (Join-Path $modelsDir $model) $stageModelsDir
    }
    $stageScriptsDir = Join-Path $stageDir "scripts"
    New-Item -ItemType Directory -Path $stageScriptsDir | Out-Null
    $faceDetectorScript = Join-Path $backendDir "scripts\detect_faces.py"
    if (-not (Test-Path $faceDetectorScript)) {
        throw "Required face detection script is missing: $faceDetectorScript"
    }
    Copy-Item $faceDetectorScript $stageScriptsDir -Force
    Copy-Item (Join-Path $backendDir "scripts\generate_vieneu_speech.py") $stageScriptsDir -Force
    Copy-Item (Join-Path $frontendDir "public\ai-ads-studio.ico") $stageDir

    $pythonArchivePath = Join-Path $stageDir $pythonRuntimeArchive
    Invoke-WebRequest -Uri $pythonRuntimeUrl -OutFile $pythonArchivePath
    Expand-Archive -LiteralPath $pythonArchivePath -DestinationPath $runtimeDir
    Remove-Item -LiteralPath $pythonArchivePath -Force

    $pythonPth = Join-Path $runtimeDir "python313._pth"
    if (-not (Test-Path $pythonPth)) {
        throw "The embedded Python runtime did not contain python313._pth."
    }
    @"
python313.zip
.
Lib\site-packages
import site
"@ | Set-Content -Path $pythonPth -Encoding ascii

    $sitePackages = Join-Path $runtimeDir "Lib\site-packages"
    New-Item -ItemType Directory -Path $sitePackages -Force | Out-Null
    & $pythonExecutable -m pip install --disable-pip-version-check --no-warn-script-location --target $sitePackages -r (Join-Path $backendDir "requirements.txt")
    if ($LASTEXITCODE -ne 0) {
        throw "Installing the bundled Python runtime dependencies failed."
    }

    # Bundle VC++ C++ standard library DLLs required by onnxruntime (piper-tts) on clean Windows installs.
    $system32Dir = Join-Path $env:SystemRoot "System32"
    foreach ($vcDll in @("msvcp140.dll", "msvcp140_1.dll")) {
        $targetDll = Join-Path $runtimeDir $vcDll
        if (-not (Test-Path $targetDll)) {
            $sourceDll = Join-Path $system32Dir $vcDll
            if (-not (Test-Path $sourceDll)) {
                throw "Required Visual C++ runtime DLL '$vcDll' was not found in '$system32Dir'."
            }
            Copy-Item $sourceDll $targetDll -Force
        }
    }

    New-Item -ItemType Directory -Path $ffmpegDir | Out-Null
    Copy-Item $ffmpegExecutable $ffmpegDir -Force
    Copy-Item $ffprobeExecutable $ffmpegDir -Force
    $ffmpegBinDirs = @(
        (Split-Path $ffmpegExecutable -Parent),
        (Split-Path $ffprobeExecutable -Parent)
    ) | Select-Object -Unique
    foreach ($binDir in $ffmpegBinDirs) {
        Get-ChildItem -Path $binDir -Filter "*.dll" -File | ForEach-Object {
            Copy-Item $_.FullName $ffmpegDir -Force
        }
    }
    $ffmpegRoot = Split-Path (Split-Path $ffmpegExecutable -Parent) -Parent
    foreach ($licenseFile in @("LICENSE", "README.txt")) {
        $licensePath = Join-Path $ffmpegRoot $licenseFile
        if (Test-Path $licensePath) {
            Copy-Item $licensePath (Join-Path $ffmpegDir ("FFmpeg-" + $licenseFile)) -Force
        }
    }

    # Verify bundled executables and Python modules work in an isolated PATH before creating the installer.
    $previousPath = $env:PATH
    $env:PATH = "$ffmpegDir;$runtimeDir;$system32Dir;$env:SystemRoot"
    try {
        & (Join-Path $ffmpegDir "ffmpeg.exe") -version | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "Bundled ffmpeg.exe failed standalone verification (exit code $LASTEXITCODE)."
        }
        & (Join-Path $ffmpegDir "ffprobe.exe") -version | Out-Null
        if ($LASTEXITCODE -ne 0) {
            throw "Bundled ffprobe.exe failed standalone verification (exit code $LASTEXITCODE)."
        }
        & (Join-Path $runtimeDir "python.exe") -c "import piper, vieneu, cv2, onnxruntime"
        if ($LASTEXITCODE -ne 0) {
            throw "Bundled Python runtime failed standalone import verification."
        }
    }
    finally {
        $env:PATH = $previousPath
    }

    $environmentLines = @(
        "PORT=8080",
        "LISTEN_ADDR=127.0.0.1:8080",
        "GROQ_API_KEY=$groqKey",
        "GROQ_MODEL=$groqModel"
    )
    foreach ($settingName in $payosVariables) {
        $environmentLines += "$settingName=$($payosSettings[$settingName])"
    }
    Set-Content -Path (Join-Path $stageDir "app.env") -Value $environmentLines -Encoding ascii

    Copy-Item (Join-Path $PSScriptRoot "windows\Start.cmd") $stageDir
    Copy-Item (Join-Path $PSScriptRoot "windows\README.txt") $stageDir
    $licenseDir = Join-Path $stageDir "licenses"
    New-Item -ItemType Directory -Path $licenseDir | Out-Null
    $pythonLicense = Join-Path $runtimeDir "LICENSE.txt"
    if (Test-Path $pythonLicense) {
        Copy-Item $pythonLicense (Join-Path $licenseDir "Python-LICENSE.txt")
    }

    New-Item -ItemType Directory -Path $releaseDir -Force | Out-Null
    $issPath = Join-Path $stageDir "AI-ADS-Studio.iss"
    $scriptContent = Get-Content $innoTemplate -Raw
    $scriptContent = $scriptContent.Replace("{{STAGE_DIR}}", $stageDir)
    $scriptContent = $scriptContent.Replace("{{OUTPUT_DIR}}", $releaseDir)
    Set-Content -Path $issPath -Value $scriptContent -Encoding utf8

    $installerName = "AI-ADS-Studio-Setup-Windows-{0}" -f (Get-Date -Format "yyyyMMdd-HHmmss")
    & $innoCompiler "/F$installerName" $issPath
    if ($LASTEXITCODE -ne 0) {
        throw "Inno Setup failed to create the installer."
    }

    $installerPath = Join-Path $releaseDir "$installerName.exe"
    if (-not (Test-Path $installerPath)) {
        throw "Inno Setup completed without producing the expected installer."
    }
    Write-Host "Windows installer created: $installerPath"
}
finally {
    Remove-Item -LiteralPath $stageDir -Recurse -Force -ErrorAction SilentlyContinue
}
