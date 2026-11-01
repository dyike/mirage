param(
    [ValidateSet('amd64', 'arm64')]
    [string]$Arch = 'amd64',
    [string]$CertificateThumbprint = $env:MIRAGE_WINDOWS_SIGN_THUMBPRINT,
    [string]$SignToolPath,
    [string]$InnoSetupPath,
    [uri]$TimestampServer = 'http://timestamp.digicert.com',
    [switch]$RequireSignature
)
$ErrorActionPreference = 'Stop'
$repo = Split-Path $PSScriptRoot -Parent
$CertificateThumbprint = ($CertificateThumbprint -replace '\s', '').ToUpperInvariant()
if ($RequireSignature -and -not $CertificateThumbprint) {
    throw 'Release signing requires -CertificateThumbprint or MIRAGE_WINDOWS_SIGN_THUMBPRINT. No installer was built.'
}
if ($CertificateThumbprint) {
    if ($CertificateThumbprint -notmatch '^[0-9A-F]{40}$') { throw 'Invalid signing certificate thumbprint' }
    if (-not $TimestampServer.IsAbsoluteUri -or $TimestampServer.Scheme -notin @('http', 'https')) {
        throw 'TimestampServer must be an absolute HTTP(S) URL'
    }
    $certificate = Get-Item -LiteralPath "Cert:\CurrentUser\My\$CertificateThumbprint"
    if (-not $certificate.HasPrivateKey -or $certificate.NotAfter -le (Get-Date)) {
        throw 'The signing certificate must have a private key and must not be expired'
    }
    if (-not $SignToolPath) {
        $SignToolPath = (Get-Command signtool.exe -ErrorAction SilentlyContinue).Source
    }
    if (-not $SignToolPath) {
        $sdk = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
        $SignToolPath = Get-ChildItem -LiteralPath $sdk -Directory -ErrorAction SilentlyContinue |
            Sort-Object Name -Descending |
            ForEach-Object { Join-Path $_.FullName 'x64\signtool.exe' } |
            Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
    }
    if (-not $SignToolPath) { throw 'Install the Windows SDK signing tools or pass -SignToolPath' }
    $SignToolPath = (Resolve-Path -LiteralPath $SignToolPath).Path
} else {
    Write-Warning 'Building an UNSIGNED development installer. This does not resolve Defender detections. Use -RequireSignature for public releases.'
}

function Assert-ReleaseSignature([string]$Path) {
    & $SignToolPath verify /pa /all /tw $Path
    if ($LASTEXITCODE -ne 0) { throw "Signature verification failed: $Path" }
    $signature = Get-AuthenticodeSignature -LiteralPath $Path
    if ($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Thumbprint -ne $CertificateThumbprint -or
        $null -eq $signature.TimeStamperCertificate) {
        throw "Missing trusted, timestamped signature from the selected publisher: $Path"
    }
}

$iscc = $InnoSetupPath
if (-not $iscc) { $iscc = (Get-Command ISCC.exe -ErrorAction SilentlyContinue).Source }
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
    $executable = Join-Path $stage 'mirage.exe'
    if ($CertificateThumbprint) {
        & $SignToolPath sign /sha1 $CertificateThumbprint /fd SHA256 /tr $TimestampServer.AbsoluteUri /td SHA256 /d Mirage $executable
        if ($LASTEXITCODE -ne 0) { throw 'Application signing failed' }
        Assert-ReleaseSignature $executable
    }
    $platform = if ($Arch -eq 'amd64') { 'x64compatible' } else { 'arm64' }
    $compilerArgs = @("/DStage=$stage", "/DVersion=$version", "/DArch=$Arch", "/DPlatform=$platform")
    if ($CertificateThumbprint) {
        # Inno must sign setup's temporary copies and its uninstaller as well.
        # $q and $f are Inno placeholders, not PowerShell variables.
        $quotedSignTool = $SignToolPath.Replace('$', '$$')
        $timestamp = $TimestampServer.AbsoluteUri.Replace('$', '$$')
        $signCommand = '$q' + $quotedSignTool + '$q sign /sha1 ' + $CertificateThumbprint +
            ' /fd SHA256 /tr $q' + $timestamp + '$q /td SHA256 /d Mirage $f'
        $compilerArgs += @('/DSigning=1', "/Smirage=$signCommand")
    }
    & $iscc @compilerArgs "$PSScriptRoot\windows-installer.iss"
    if ($LASTEXITCODE -ne 0) { throw 'Installer build failed' }
    $installer = Join-Path $repo "dist\Mirage-$version-windows-$Arch-setup.exe"
    if ($CertificateThumbprint) { Assert-ReleaseSignature $installer }
    $files = @($executable, $installer) | ForEach-Object {
        $hash = (Get-FileHash -LiteralPath $_ -Algorithm SHA256).Hash.ToLowerInvariant()
        $signature = Get-AuthenticodeSignature -LiteralPath $_
        $checksumPath = $_ + '.sha256'
        "$hash  $(Split-Path $_ -Leaf)" | Set-Content -LiteralPath $checksumPath -Encoding ASCII
        $relativePath = $_.Substring((Join-Path $repo 'dist').Length + 1).Replace('\', '/')
        [ordered]@{ file = $relativePath; sha256 = $hash; signature = [string]$signature.Status }
    }
    [ordered]@{ version = $version; architecture = $Arch; signingThumbprint = $CertificateThumbprint; files = @($files) } |
        ConvertTo-Json -Depth 4 | Set-Content -LiteralPath "$installer.manifest.json" -Encoding UTF8
    Write-Host "Built: $installer"
} finally {
    Pop-Location
}
