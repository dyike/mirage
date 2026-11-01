param(
    [ValidateSet('amd64', 'arm64')]
    [string]$Arch = 'amd64'
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$iscc = (Get-Command ISCC.exe -ErrorAction SilentlyContinue).Source
if (-not $iscc) {
    $iscc = @(
        "$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe"
        "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe"
    ) | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
}
if (-not $iscc) {
    throw 'Install Inno Setup 6 with: winget install --id JRSoftware.InnoSetup --exact'
}

Push-Location $repo
try {
    $config = Get-Content -Raw keel.json | ConvertFrom-Json
    $version = "$($config.version).$($config.build)"
    $stage = Join-Path $repo "dist\windows-$Arch"
    keel build -target windows -arch $Arch -o $stage
    if ($LASTEXITCODE -ne 0) { throw 'Keel build failed' }
    $platform = if ($Arch -eq 'amd64') { 'x64compatible' } else { 'arm64' }
    & $iscc "/DStage=$stage" "/DVersion=$version" "/DArch=$Arch" "/DPlatform=$platform" "$PSScriptRoot\windows-installer.iss"
    if ($LASTEXITCODE -ne 0) { throw 'Installer build failed' }
} finally {
    Pop-Location
}
